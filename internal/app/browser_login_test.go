package app

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/merefield/termcourse/internal/discourse"
)

func TestBrowserLoginApprovesAndReusesKey(t *testing.T) {
	for _, env := range []string{"XDG_CONFIG_HOME", "HOME", "AppData"} {
		t.Setenv(env, t.TempDir())
	}
	const key = "private-test-key"
	const userCode = "ABCD-EFGH"
	deviceCode := strings.Repeat("a", 64)
	expiry := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	type attempt struct {
		id      string
		payload string
	}
	var approval atomic.Pointer[attempt]
	var requests, polls, validations atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Api-Key") != "" || r.Header.Get("User-Api-Client-Id") != "" {
			t.Error("user credential was sent to a different origin")
		}
		fmt.Fprint(w, "image")
	}))
	defer cdn.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user-api-key/device.json":
			requests.Add(1)
			var data struct {
				App       string `json:"application_name"`
				PublicKey string `json:"public_key"`
				ClientID  string `json:"client_id"`
				Nonce     string `json:"nonce"`
				Padding   string `json:"padding"`
				Scopes    string `json:"scopes"`
			}
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil || r.Method != http.MethodPost ||
				r.Header.Get("User-Api-Key") != "" || data.App != "Termcourse" ||
				data.Padding != "oaep" || data.Scopes != "write,session_info" || data.Nonce == "" || data.ClientID == "" {
				t.Error("invalid device request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			block, _ := pem.Decode([]byte(data.PublicKey))
			if block == nil {
				t.Error("missing PEM public key")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
			publicKey, ok := parsed.(*rsa.PublicKey)
			if err != nil || !ok {
				t.Error("invalid public key")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			body, _ := json.Marshal(discourse.JSON{"key": key, "nonce": data.Nonce, "expires_at": expiry})
			ciphertext, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, publicKey, body, nil)
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			approval.Store(&attempt{data.ClientID, base64.StdEncoding.EncodeToString(ciphertext)})
			json.NewEncoder(w).Encode(discourse.JSON{
				"device_code": deviceCode, "user_code": userCode, "verification_uri": "http://" + r.Host + "/user-api-key/activate",
				"expires_in": 10, "interval": 1,
			})
		case "/user-api-key/device/poll.json":
			var data map[string]string
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil || data["device_code"] != deviceCode {
				t.Error("poll did not use the device code")
			}
			if polls.Add(1) == 1 {
				fmt.Fprint(w, `{"status":"authorization_pending"}`)
				return
			}
			item := approval.Load()
			if item == nil {
				t.Error("polled before starting authorization")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			json.NewEncoder(w).Encode(discourse.JSON{"status": "authorized", "payload": item.payload})
		case "/session/current.json":
			item := approval.Load()
			if item == nil || r.Header.Get("User-Api-Key") != key || r.Header.Get("User-Api-Client-Id") != item.id ||
				r.Header.Get("Api-Key") != "" || r.Header.Get("Api-Username") != "" {
				t.Error("current-user check did not use the authorized user key")
			}
			validations.Add(1)
			fmt.Fprint(w, `{"current_user":{"username":"reader"}}`)
		case "/image":
			http.Redirect(w, r, cdn.URL, http.StatusFound)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	var stdout, stderr bytes.Buffer
	client, _, err := signInWithBrowser(server.URL, "en", &stdout, &stderr, false)
	if err != nil {
		t.Fatal(err)
	}
	if message := stdout.String(); !strings.Contains(message, server.URL+"/user-api-key/activate") ||
		!strings.Contains(message, userCode) || strings.Contains(message, key) || strings.Contains(message, deviceCode) {
		t.Fatalf("unexpected browser instructions %q", message)
	}
	path, err := browserCredentialPath(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if saved, err := readBrowserCredential(path); err != nil || saved.Key != key || !saved.ExpiresAt.Equal(expiry) {
		t.Fatal("issued credential and expiry were not saved")
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatal("saved credential is not owner-only")
		}
	}
	stdout.Reset()
	if _, _, err := signInWithBrowser(server.URL, "en", &stdout, &stderr, false); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 1 || polls.Load() != 2 || validations.Load() != 2 || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("cached sign-in started another approval or printed an error: output=%q error=%q", stdout.String(), stderr.String())
	}
	if data, err := client.GetBytes("/image", 20); err != nil || string(data) != "image" {
		t.Fatalf("cross-origin image = %q, %v", data, err)
	}
}

func TestBrowserLoginRetainsSavedKeyOnRateLimit(t *testing.T) {
	for _, env := range []string{"XDG_CONFIG_HOME", "HOME", "AppData"} {
		t.Setenv(env, t.TempDir())
	}
	t.Setenv("TERMCOURSE_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "missing.yml"))
	for _, env := range []string{"DISCOURSE_USERNAME", "DISCOURSE_PASSWORD", "DISCOURSE_EMAIL", "DISCOURSE_API_KEY", "DISCOURSE_API_USERNAME"} {
		t.Setenv(env, "")
	}
	const key = "private-test-key"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/session/current.json" || r.Header.Get("User-Api-Key") != key {
			t.Error("expected to validate the saved browser credential")
		}
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, "private-response")
	}))
	defer server.Close()
	path, err := browserCredentialPath(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveBrowserCredential(path, discourse.UserAPICredential{Key: key, ClientID: "client"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--browser-login"}, {}} {
		var stdout, stderr bytes.Buffer
		status := Run(append(args, "--lang", "en", server.URL), emailLoginInput(t, ""), &stdout, &stderr)
		if diagnostic := stderr.String(); status != 1 || stdout.Len() != 0 ||
			!strings.Contains(diagnostic, "Browser sign-in: HTTP 429\nRetry available in") ||
			strings.Contains(diagnostic, key) || strings.Contains(diagnostic, "private-response") {
			t.Fatalf("unexpected cached login diagnostic: status=%d output=%q diagnostic=%q", status, stdout.String(), diagnostic)
		}
	}
	if saved, err := readBrowserCredential(path); err != nil || saved.Key != key {
		t.Fatal("temporary rate limit lost the saved credential")
	}
}
