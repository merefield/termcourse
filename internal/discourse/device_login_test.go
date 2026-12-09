package discourse

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDeviceApprovalRejectsDifferentNonce(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	plaintext := []byte(`{"key":"private-key","nonce":"different-nonce"}`)
	ciphertext, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, &key.PublicKey, plaintext, nil)
	if err != nil {
		t.Fatal(err)
	}
	if credential, err := decodeDeviceApproval(key, base64.StdEncoding.EncodeToString(ciphertext), "client", "expected-nonce"); credential.Key != "" || !errors.Is(err, ErrDeviceInvalid) {
		t.Fatal("accepted a key from a different authorization")
	}
}

func TestDeviceLoginRejectsForeignApprovalPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != deviceRequestPath {
			t.Error("an invalid authorization request was polled")
		}
		json.NewEncoder(w).Encode(JSON{
			"device_code": strings.Repeat("a", 64), "user_code": "ABCD-EFGH",
			"verification_uri": "https://other.example/user-api-key/activate", "expires_in": 60, "interval": 5,
		})
	}))
	defer server.Close()
	client, err := NewClient(server.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.AuthorizeDevice(t.Context(), func(_, _ string) { t.Error("foreign approval page was displayed") })
	if !errors.Is(err, ErrDeviceInvalid) {
		t.Fatalf("expected invalid authorization response, got %v", err)
	}
}

func TestDevicePollHandlesRateLimitAndDenial(t *testing.T) {
	var polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != devicePollPath || r.Method != http.MethodPost {
			t.Error("unexpected device poll request")
		}
		if polls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		io.WriteString(w, `{"status":"access_denied"}`)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err := client.pollDeviceApproval(ctx, strings.Repeat("a", 64), time.Millisecond); !errors.Is(err, ErrDeviceDenied) || polls.Load() != 2 {
		t.Fatalf("poll count = %d, error = %v, want a retry followed by denial", polls.Load(), err)
	}
}
