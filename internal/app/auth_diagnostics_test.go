package app

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAuthenticationFailureDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name          string
		status        int
		body          string
		currentStatus int
		want          []string
		interactive   bool
		api           bool
		mfa           bool
		wantCurrent   int32
	}{
		{"HTTP failure", 403, `<html>secret-marker</html>`, 404, []string{"login: HTTP 403 (reason not identified)"}, false, false, false, 0},
		{"JSON failure", 200, `{"error":"secret-marker"}`, 200, []string{"login: server returned an error response"}, false, false, false, 0},
		{"CSRF acquisition failure", 403, "", 404, []string{"login: CSRF acquisition: JSON: HTTP 403; HTML: CSRF token missing"}, false, false, false, 0},
		{"BAD CSRF", 403, `["BAD CSRF"]`, 404, []string{"login: HTTP 403 (Discourse rejected CSRF)"}, false, false, false, 0},
		{"invalid JSON", 200, `<html>secret-marker</html>`, 200, []string{"login: invalid JSON response"}, false, false, false, 0},
		{"verification failure", 200, `{"user":{"username":"secret-marker"}}`, 503, []string{"login current-user check: HTTP 503"}, false, false, false, 1},
		{"interactive failure", 403, `{"errors":["secret-marker"],"error_type":"invalid_access"}`, 404, []string{"interactive login: HTTP 403 (Discourse denied password sign-in; check the forum’s sign-in options)"}, true, false, false, 0},
		{"API fallback", 403, `{"error":"secret-marker"}`, 401, []string{"login: HTTP 403", "API current-user check: HTTP 401"}, false, true, false, 1},
		{"MFA failure", 403, `{"error":"secret-marker"}`, 404, []string{"second-factor login: HTTP 403"}, false, false, true, 0},
		{"interactive MFA failure", 403, `{"error":"secret-marker"}`, 404, []string{"interactive second-factor login: HTTP 403"}, true, false, true, 0},
		{"interactive MFA accepted then verification failure", 200, `{"user":{"username":"secret-marker"}}`, 503, []string{"interactive current-user check: HTTP 503"}, true, false, true, 1},
		{"interactive invalid JSON", 200, `<html>secret-marker</html>`, 200, []string{"interactive login: invalid JSON response"}, true, false, false, 0},
		{"interactive MFA invalid JSON", 200, `<html>secret-marker</html>`, 200, []string{"interactive second-factor login: invalid JSON response"}, true, false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, key := range []string{"DISCOURSE_USERNAME", "DISCOURSE_PASSWORD", "DISCOURSE_EMAIL", "DISCOURSE_API_KEY", "DISCOURSE_API_USERNAME", "TERMCOURSE_THEME", "TERMCOURSE_THEME_FILE", "TERMCOURSE_HTTP_DEBUG"} {
				t.Setenv(key, "")
			}
			t.Setenv("TERMCOURSE_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "missing.yml"))
			var currentRequests, mfaRequests atomic.Int32
			stdin, input, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer stdin.Close()
			defer input.Close()
			// Supply the password and OTP separately: prompt creates a new buffered reader.
			if tc.interactive || tc.mfa {
				if _, err := fmt.Fprintln(input, "secret-marker"); err != nil {
					t.Fatal(err)
				}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/session/csrf.json":
					if tc.name == "CSRF acquisition failure" {
						w.WriteHeader(http.StatusForbidden)
						_, _ = io.WriteString(w, "secret-marker")
						return
					}
					_, _ = io.WriteString(w, `{"csrf":"secret-marker"}`)
				case "/":
					if tc.name != "CSRF acquisition failure" {
						t.Error("unexpected HTML fallback")
					}
					_, _ = io.WriteString(w, "<html>secret-marker</html>")
				case "/session.json":
					if tc.name == "CSRF acquisition failure" {
						t.Error("credential POST after failed CSRF acquisition")
					}
					body, _ := io.ReadAll(r.Body)
					if tc.mfa && !bytes.Contains(body, []byte(`"second_factor_token"`)) {
						if tc.interactive {
							if _, err := fmt.Fprintln(input, "secret-marker"); err != nil {
								t.Error(err)
							}
						}
						w.WriteHeader(401)
						_, _ = io.WriteString(w, `{"second_factor_required":true}`)
						return
					}
					if tc.mfa {
						mfaRequests.Add(1)
						if !bytes.Contains(body, []byte(`"second_factor_token":"secret-marker"`)) {
							t.Error("second-factor token not sent")
						}
					}
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.body)
				case "/session/current.json":
					currentRequests.Add(1)
					if tc.mfa && mfaRequests.Load() == 0 {
						t.Error("current user checked before second factor")
					}
					w.WriteHeader(tc.currentStatus)
					_, _ = io.WriteString(w, `{}`)
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
					w.WriteHeader(500)
				}
			}))
			defer server.Close()
			argv := []string{"--lang", "en", "--username", "secret-marker", server.URL}
			if !tc.interactive {
				argv = append(argv, "--password", "secret-marker")
			}
			if tc.api {
				argv = append(argv, "--api-key", "secret-marker", "--api-username", "secret-marker")
			}
			var stdout, stderr bytes.Buffer
			if status := Run(argv, stdin, &stdout, &stderr); status != 1 {
				t.Fatalf("status = %d, stderr = %q", status, stderr.String())
			}
			if got := currentRequests.Load(); got != tc.wantCurrent {
				t.Errorf("current-user requests = %d, want %d", got, tc.wantCurrent)
			}
			if tc.mfa && mfaRequests.Load() != 1 {
				t.Error("expected one second-factor request")
			}
			for _, want := range append(tc.want, "Login failed.") {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr = %q, missing %q", stderr.String(), want)
				}
			}
			if tc.wantCurrent == 0 && strings.Contains(stderr.String(), "no authenticated username returned") {
				t.Fatal("redundant current-user failure after login rejection")
			}
			if strings.Contains(stderr.String(), "secret-marker") {
				t.Fatal("authentication diagnostic leaked sensitive data")
			}
			if tc.mfa && strings.Contains(stderr.String(), "login: HTTP 401") {
				t.Fatal("initial MFA challenge reported as a failure")
			}
		})
	}
}
