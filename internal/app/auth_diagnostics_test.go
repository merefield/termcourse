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
	}{
		{"HTTP failure", 403, `<html>secret-marker</html>`, 404, []string{"login: HTTP 403", "no authenticated username returned"}, false, false, false},
		{"JSON failure", 200, `{"error":"secret-marker"}`, 200, []string{"login: server returned an error response", "no authenticated username returned"}, false, false, false},
		{"invalid JSON", 200, `<html>secret-marker</html>`, 200, []string{"login: invalid JSON response"}, false, false, false},
		{"verification failure", 200, `{"user":{"username":"secret-marker"}}`, 503, []string{"login current-user check: HTTP 503"}, false, false, false},
		{"interactive failure", 403, `{"error":"secret-marker"}`, 404, []string{"interactive login: HTTP 403", "no authenticated username returned"}, true, false, false},
		{"API fallback", 403, `{"error":"secret-marker"}`, 401, []string{"login: HTTP 403", "API current-user check: HTTP 401"}, false, true, false},
		{"MFA failure", 403, `{"error":"secret-marker"}`, 404, []string{"second-factor login: HTTP 403"}, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, key := range []string{"DISCOURSE_USERNAME", "DISCOURSE_PASSWORD", "DISCOURSE_API_KEY", "DISCOURSE_API_USERNAME", "TERMCOURSE_THEME", "TERMCOURSE_THEME_FILE", "TERMCOURSE_HTTP_DEBUG"} {
				t.Setenv(key, "")
			}
			t.Setenv("TERMCOURSE_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "missing.yml"))
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/session/csrf.json":
					_, _ = io.WriteString(w, `{"csrf":"secret-marker"}`)
				case "/session.json":
					body, _ := io.ReadAll(r.Body)
					if tc.mfa && !bytes.Contains(body, []byte(`"second_factor_token"`)) {
						w.WriteHeader(401)
						_, _ = io.WriteString(w, `{"second_factor_required":true}`)
						return
					}
					if tc.mfa && !bytes.Contains(body, []byte(`"second_factor_token":"secret-marker"`)) {
						t.Error("second-factor token not sent")
					}
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.body)
				case "/session/current.json":
					w.WriteHeader(tc.currentStatus)
					_, _ = io.WriteString(w, `{}`)
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
					w.WriteHeader(500)
				}
			}))
			defer server.Close()
			stdin, err := os.CreateTemp(t.TempDir(), "stdin")
			if err != nil {
				t.Fatal(err)
			}
			defer stdin.Close()
			if _, err := fmt.Fprintln(stdin, "secret-marker"); err != nil {
				t.Fatal(err)
			}
			if _, err := stdin.Seek(0, io.SeekStart); err != nil {
				t.Fatal(err)
			}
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
			for _, want := range append(tc.want, "Login failed.") {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr = %q, missing %q", stderr.String(), want)
				}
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
