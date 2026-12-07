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

func TestLoginStopsAfterCSRFError(t *testing.T) {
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
				t.Error("credential POST after failed CSRF acquisition")
				w.WriteHeader(500)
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
		if login != nil || err == nil || !errors.As(err, &httpErr) || httpErr.Status != 503 || !errors.Is(err, errCSRFMissing) {
			t.Fatalf("login = %#v, %v", login, err)
		}
		if got := AuthErrorSummary(err); got != "CSRF acquisition: JSON: CSRF token missing; HTML: HTTP 503" {
			t.Fatalf("summary = %q", got)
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
		for _, want := range []string{"http_auth_csrf_json missing token", "http_auth_csrf_html error=HTTP 503", "http_auth_csrf_failed error=CSRF acquisition: JSON: CSRF token missing; HTML: HTTP 503"} {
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

func TestLoginHTMLCSRFFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/session/csrf.json":
			// A non-string token must not be used.
			_, _ = io.WriteString(w, `{"csrf":123}`)
		case "/":
			if r.Header.Get("Accept") != "text/html" {
				t.Error("HTML fallback did not request HTML")
			}
			http.SetCookie(w, &http.Cookie{Name: "_forum_session", Value: "session-marker", Path: "/"})
			_, _ = io.WriteString(w, `<html><head><script>var x = '<meta name="csrf-token" content="wrong">';</script><META content='token&amp;value' name='csrf-token' /></head></html>`)
		case "/session.json":
			if r.Header.Get("X-CSRF-Token") != "token&value" {
				t.Error("wrong HTML CSRF token")
			}
			if cookie, err := r.Cookie("_forum_session"); err != nil || cookie.Value != "session-marker" {
				t.Error("missing HTML fallback session cookie")
			}
			_, _ = io.WriteString(w, `{"user":{"username":"user"}}`)
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()
	client, err := NewClient(server.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	login, err := client.Login("user", "password", "", 1)
	if err != nil || String(Map(login["user"])["username"]) != "user" {
		t.Fatalf("login = %#v, %v", login, err)
	}
}

func TestLoginForbiddenClassificationAndRedaction(t *testing.T) {
	for _, tc := range []struct {
		name, body, contentType, summary, kind string
	}{
		{"CSRF", `["BAD CSRF"]`, "text/plain", "HTTP 403 (Discourse rejected CSRF)", "bad_csrf"},
		{"HTML", `<html>secret-marker</html>`, "text/html; secret-marker=secret-marker", "HTTP 403 (reason not identified)", "html"},
		{"Discourse invalid_access", `{"errors":["secret-marker"],"error_type":"invalid_access"}`, "application/json", "HTTP 403 (Discourse denied password sign-in; check the forum’s sign-in options)", "invalid_access"},
		{"Discourse invalid_access with HTML content type", `{"errors":["secret-marker"],"error_type":"invalid_access"}`, "text/html; charset=utf-8", "HTTP 403 (Discourse denied password sign-in; check the forum’s sign-in options)", "invalid_access"},
		{"Unknown error type", `{"error_type":"secret-marker"}`, "application/json", "HTTP 403 (reason not identified)", "json"},
		{"JSON", `{"error":"secret-marker"}`, "application/json", "HTTP 403 (reason not identified)", "json"},
		{"other", "secret-marker", "text/plain", "HTTP 403 (reason not identified)", "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
				t.Setenv(key, dir)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/session/csrf.json":
					http.SetCookie(w, &http.Cookie{Name: "_forum_session", Value: "secret-marker", Path: "/"})
					_, _ = io.WriteString(w, `{"csrf":"secret-marker"}`)
				case "/session.json":
					w.Header().Set("Content-Type", tc.contentType)
					for _, key := range []string{"Server", "Via", "CF-Ray", "CF-Mitigated", "Retry-After", "Discourse-Rate-Limit-Error-Code"} {
						w.Header().Set(key, "secret-marker")
					}
					w.WriteHeader(http.StatusForbidden)
					_, _ = io.WriteString(w, tc.body)
				default:
					t.Error("unexpected request")
				}
			}))
			defer server.Close()
			client, err := NewClient(server.URL, "", "")
			if err != nil {
				t.Fatal(err)
			}
			client.SetDebug(true)
			login, err := client.Login("secret-marker", "secret-marker", "", 1)
			if err != nil || LoginResponseSummary(login) != tc.summary {
				t.Fatalf("summary = %q, error = %v", LoginResponseSummary(login), err)
			}
			log, err := os.ReadFile(filepath.Join(dir, "termcourse_http_debug.txt"))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"source=json token_present=true", "csrf_header_present=true cookie_count=1", "proxy_used=", "status=403 content_type=", "via_present=true", "cf_ray_present=true", "cf_mitigated_present=true", "kind=" + tc.kind} {
				if !strings.Contains(string(log), want) {
					t.Errorf("debug log missing %q", want)
				}
			}
			if strings.Contains(string(log), "secret-marker") {
				t.Fatal("debug log leaked sensitive data")
			}
		})
	}
}

func TestCSRFRedirectsRemainUnfollowedAndRedacted(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, dir)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/session/csrf.json":
			w.Header().Set("Location", "/redirect?token=secret-marker")
		case "/":
			w.Header().Set("Location", "https://example.invalid/secret-marker")
		default:
			t.Error("unexpected redirect or credential submission")
		}
		w.WriteHeader(http.StatusFound)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	client.SetDebug(true)
	if _, err := client.Login("secret-marker", "secret-marker", "", 1); err == nil ||
		AuthErrorSummary(err) != "CSRF acquisition: JSON: HTTP 302; HTML: HTTP 302" {
		t.Fatalf("summary = %q", AuthErrorSummary(err))
	}
	log, err := os.ReadFile(filepath.Join(dir, "termcourse_http_debug.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"redirect=same_origin", "redirect=cross_origin"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(string(log), "secret-marker") {
		t.Fatal("debug log leaked redirect location")
	}
}
