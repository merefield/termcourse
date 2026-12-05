package discourse

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoginKeepsHTTPResponsesForMFA(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		mfa        bool
	}{
		{"MFA", `{"second_factor_required":true}`, true},
		{"HTML", `<html>secret-marker</html>`, false},
		{"null", `null`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/session/csrf.json" {
					_, _ = io.WriteString(w, `{"csrf":"token"}`)
					return
				}
				w.WriteHeader(401)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			client, err := NewClient(server.URL, "", "")
			if err != nil {
				t.Fatal(err)
			}
			login, err := client.Login("user", "password", "", 1)
			if err != nil || Int(login["__http_status"]) != 401 || Bool(login["second_factor_required"]) != tc.mfa {
				t.Fatalf("login = %#v, %v", login, err)
			}
		})
	}
}

func TestLoginContinuesAfterCSRFError(t *testing.T) {
	for _, debug := range []bool{false, true} {
		dir := t.TempDir()
		for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
			t.Setenv(key, dir)
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/session/csrf.json":
				_, _ = io.WriteString(w, `{}`)
			case "/":
				w.WriteHeader(503)
				_, _ = io.WriteString(w, "secret-marker")
			case "/session.json":
				_, _ = io.WriteString(w, `{"user":{"username":"user"}}`)
			default:
				w.WriteHeader(500)
			}
		}))
		defer server.Close()
		client, err := NewClient(server.URL, "", "")
		if err != nil {
			t.Fatal(err)
		}
		client.SetDebug(debug)
		_, csrfErr := client.EnsureCSRF()
		var httpErr *HTTPError
		if !errors.As(csrfErr, &httpErr) || httpErr.Status != 503 {
			t.Fatalf("CSRF error = %v", csrfErr)
		}
		login, err := client.Login("user", "secret-marker", "", 1)
		if err != nil || String(Map(login["user"])["username"]) != "user" {
			t.Fatalf("login = %#v, %v", login, err)
		}
		log, err := os.ReadFile(filepath.Join(dir, "termcourse_http_debug.txt"))
		if !debug {
			if !os.IsNotExist(err) {
				t.Fatalf("debug disabled but log read error = %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"http_auth_csrf_json missing token", "http_auth_csrf_html error=HTTP 503", "http_auth_csrf_failed error=HTTP 503"} {
			if !strings.Contains(string(log), want) {
				t.Errorf("debug log missing %q", want)
			}
		}
		if strings.Contains(string(log), "secret-marker") {
			t.Fatal("debug log leaked sensitive data")
		}
	}
}

func TestAuthErrorSummaryDoesNotExposeDetails(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&HTTPError{Status: 403, Body: []byte("secret-marker")}, "HTTP 403"},
		{&url.Error{Op: "Get", URL: "https://example.org/?token=secret-marker", Err: &net.DNSError{Err: "secret-marker"}}, "DNS lookup failed"},
		{&url.Error{Op: "Get", URL: "https://example.org/?token=secret-marker", Err: errors.New("secret-marker")}, "network or request error"},
		{errors.New("secret-marker"), "unexpected error"},
	} {
		if got := AuthErrorSummary(tc.err); got != tc.want {
			t.Errorf("summary = %q, want %q", got, tc.want)
		}
	}
}
