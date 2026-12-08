package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/merefield/termcourse/internal/discourse"
)

func emailLoginInput(t *testing.T, data string) *os.File {
	t.Helper()
	in, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close() })
	if _, err = io.WriteString(writer, data); err != nil {
		writer.Close()
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return in
}

func TestEmailCodeSignIn(t *testing.T) {
	const address, code = "reader@example.com", "001234"
	for _, test := range []struct {
		name, email, input, verifyResponse, wantError string
		wantVerification                              int32
		backupCode                                    bool
	}{
		{name: "interactive with backup code", input: address + "\n  " + code + "\r\nbackup-value\n", wantVerification: 2, backupCode: true},
		{name: "configured email", email: address, input: code + "\n", wantVerification: 1},
		{name: "invalid pasted code", email: address, input: "123\n", wantError: "Enter all six digits"},
		{name: "rejected code", email: address, input: code + "\n", verifyResponse: `{"error":"private-marker"}`, wantError: "Discourse rejected the sign-in", wantVerification: 1},
		{name: "security key required", email: address, input: code + "\n", verifyResponse: `{"second_factor_required":true,"security_key_required":true}`, wantError: "Continue sign-in in your browser", wantVerification: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			var verifications, deliveries, sessionChecks atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/session/csrf.json":
					if cookie, _ := r.Cookie("_t"); cookie != nil && cookie.Value == "signed-in" {
						io.WriteString(w, `{"csrf":"signed-in-csrf"}`)
					} else {
						io.WriteString(w, `{"csrf":"initial-csrf"}`)
					}
				case "/session/hp.json":
					http.SetCookie(w, &http.Cookie{Name: "challenge-session", Value: "session-value", Path: "/"})
					io.WriteString(w, `{"value":"field-value","challenge":"abc123"}`)
				case "/session/login-code.json", "/session/login-code/verify.json":
					cookie, _ := r.Cookie("challenge-session")
					if r.Method != http.MethodPost || r.Header.Get("X-CSRF-Token") != "initial-csrf" || cookie == nil || cookie.Value != "session-value" {
						t.Error("email-code requests must use the original cookie and CSRF token")
					}
					var payload discourse.JSON
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
						t.Error(err)
						return
					}
					if payload["email"] != address {
						t.Error("email login used the wrong address")
					}
					if r.URL.Path == "/session/login-code.json" {
						deliveries.Add(1)
						if payload["password_confirmation"] != "field-value" || payload["challenge"] != "321cba" {
							t.Error("incorrect session challenge response")
						}
						io.WriteString(w, `{"success":"OK"}`)
						return
					}
					attempt := verifications.Add(1)
					if payload["code"] != code || payload["password"] != nil || payload["username"] != nil {
						t.Error("verification should send the original code and email")
					}
					if test.verifyResponse != "" {
						io.WriteString(w, test.verifyResponse)
						return
					}
					if test.backupCode && attempt == 1 {
						io.WriteString(w, `{"second_factor_required":true,"totp_enabled":false,"backup_codes_enabled":true}`)
						return
					}
					if test.backupCode && (payload["second_factor_token"] != "backup-value" || discourse.Int(payload["second_factor_method"]) != 2) {
						t.Error("the backup code and method should accompany the email code")
					}
					http.SetCookie(w, &http.Cookie{Name: "_t", Value: "signed-in", Path: "/"})
					io.WriteString(w, `{"user":{"username":"reader"}}`)
				case "/session/current.json":
					sessionChecks.Add(1)
					cookie, _ := r.Cookie("_t")
					if cookie == nil || cookie.Value != "signed-in" || r.Header.Get("X-CSRF-Token") != "signed-in-csrf" {
						t.Error("the session check needs the signed-in cookie and refreshed CSRF token")
					}
					io.WriteString(w, `{"current_user":{"username":"reader"}}`)
				default:
					t.Errorf("unexpected request to %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			client, err := discourse.NewClient(server.URL, "", "")
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			current, err := signInWithEmailCode(client, emailLoginInput(t, test.input), &output, "en", test.email)
			if test.wantError == "" {
				if err != nil || discourse.Map(current["current_user"])["username"] != "reader" || sessionChecks.Load() != 1 {
					t.Fatalf("email-code sign-in failed: %v", err)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), test.wantError) || sessionChecks.Load() != 0 {
					t.Fatalf("failure = %v, want %q with no session check", err, test.wantError)
				}
				if strings.Contains(err.Error(), "private-marker") {
					t.Fatal("server error body leaked into the diagnostic")
				}
			}
			if deliveries.Load() != 1 || verifications.Load() != test.wantVerification {
				t.Fatalf("email deliveries and verifications = %d, %d", deliveries.Load(), verifications.Load())
			}
			prompts := output.String()
			if strings.Contains(prompts, "Email address:") != (test.email == "") ||
				!strings.Contains(prompts, "Paste the six-digit code") ||
				strings.Contains(prompts, "Enter backup code:") != test.backupCode ||
				strings.Contains(prompts, code) || strings.Contains(prompts, "backup-value") {
				t.Fatalf("unexpected prompts: %q", prompts)
			}
		})
	}
}

func TestEmailCodeLoginUsesHostCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.yml")
	if err := os.WriteFile(path, []byte("sites:\n  127.0.0.1:\n    auth: email_code\n    email_env: TERMCOURSE_TEST_EMAIL\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERMCOURSE_CREDENTIALS_FILE", path)
	t.Setenv("TERMCOURSE_TEST_EMAIL", "configured@example.com")
	t.Setenv("DISCOURSE_EMAIL", "generic@example.com")
	var deliveries atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/session/csrf.json":
			io.WriteString(w, `{"csrf":"csrf"}`)
		case "/session/hp.json":
			io.WriteString(w, `{"value":"value","challenge":"challenge"}`)
		case "/session/login-code.json":
			deliveries.Add(1)
			var payload discourse.JSON
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["email"] != "configured@example.com" {
				t.Error("expected the host-specific email address")
			}
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":"private-marker"}`)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	var stdout, stderr bytes.Buffer
	status := Run([]string{"--lang", "en", server.URL}, emailLoginInput(t, ""), &stdout, &stderr)
	if status != 1 || deliveries.Load() != 1 || !strings.Contains(stderr.String(), "HTTP 404") ||
		strings.Contains(stderr.String(), "private-marker") || stdout.Len() != 0 {
		t.Fatalf("code sign-in status = %d, output = %q, error = %q", status, stdout.String(), stderr.String())
	}
}

func TestEmailCodeLoginShowsRetryInformation(t *testing.T) {
	const code = "001234"
	const privateText = "private-marker"
	for _, test := range []struct {
		name, header, body, want string
		verify                   bool
	}{
		{"retry header takes precedence", "90", `{"error_type":"rate_limit","extras":{"wait_seconds":12}}`, "Retry available in 1m ", false},
		{"JSON retry fallback", "invalid", `{"error_type":"rate_limit","extras":{"wait_seconds":45}}`, "Retry available in 45s (at ", false},
		{"JSON numeric time left", "", `{"extras":{"time_left":45}}`, "Retry available in 45s (at ", false},
		{"no duration", "", `<html>private-marker</html>`, "The server did not provide a retry time.", false},
		{"redacts free-form duration", "", `{"extras":{"time_left":"private-marker"}}`, "The server did not provide a retry time.", false},
		{"code verification limit", "90", "", "Retry available in 1m ", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var deliveries, verifications atomic.Int32
			rateLimit := func(w http.ResponseWriter) {
				if test.header != "" {
					w.Header().Set("Retry-After", test.header)
				}
				w.Header().Set("Discourse-Rate-Limit-Error-Code", privateText)
				w.WriteHeader(http.StatusTooManyRequests)
				io.WriteString(w, test.body)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/session/csrf.json":
					io.WriteString(w, `{"csrf":"csrf"}`)
				case "/session/hp.json":
					io.WriteString(w, `{"value":"value","challenge":"challenge"}`)
				case "/session/login-code.json":
					deliveries.Add(1)
					if test.verify {
						io.WriteString(w, `{"success":"OK"}`)
					} else {
						rateLimit(w)
					}
				case "/session/login-code/verify.json":
					verifications.Add(1)
					rateLimit(w)
				default:
					t.Errorf("unexpected request to %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			var stdout, stderr bytes.Buffer
			args := []string{"--email-code", "--email", "reader@example.com", "--lang", "en", server.URL}
			status := Run(args, emailLoginInput(t, code+"\n"), &stdout, &stderr)
			stage := "Request email code"
			wantVerifications := int32(0)
			if test.verify {
				stage = "Verify email code"
				wantVerifications = 1
			}
			diagnostic := stderr.String()
			if status != 1 || !strings.Contains(diagnostic, stage+": HTTP 429\n"+test.want) ||
				strings.Contains(diagnostic, privateText) || strings.Contains(diagnostic, code) {
				t.Fatalf("code sign-in status = %d, diagnostic = %q, want %q", status, diagnostic, test.want)
			}
			if deliveries.Load() != 1 || verifications.Load() != wantVerifications ||
				strings.Contains(stdout.String(), "Paste the six-digit code") != test.verify {
				t.Fatalf("deliveries = %d, verifications = %d, prompts = %q", deliveries.Load(), verifications.Load(), stdout.String())
			}
		})
	}
}
