package discourse

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" // Discourse uses OAEP with SHA-1 for this protocol.
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	deviceRequestPath = "/user-api-key/device.json"
	devicePollPath    = "/user-api-key/device/poll.json"
)

var (
	ErrDeviceInsecureURL = errors.New("browser sign-in requires HTTPS")
	ErrDeviceDenied      = errors.New("browser sign-in denied")
	ErrDeviceExpired     = errors.New("device code expired")
	ErrDeviceInvalid     = errors.New("invalid device authorization response")
	deviceUserCode       = regexp.MustCompile(`^[A-Z0-9]{4}-[A-Z0-9]{4}$`)
	deviceCode           = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
)

type UserAPICredential struct {
	Key       string    `json:"key"`
	ClientID  string    `json:"client_id"`
	ExpiresAt time.Time `json:"expires_at,omitzero"`
}

func NewUserAPIClient(baseURL string, credential UserAPICredential) (*Client, error) {
	base, err := deviceLoginURL(baseURL)
	if err != nil {
		return nil, err
	}
	if !printableToken(credential.Key) || !printableToken(credential.ClientID) {
		return nil, ErrDeviceInvalid
	}
	client, err := NewClient(baseURL, "", "")
	if err != nil {
		return nil, err
	}
	client.userAPI = credential
	client.userOrigin = webOrigin(base)
	return client, nil
}

// AuthorizeDevice obtains a scoped User API Key after approval in a browser.
func (c *Client) AuthorizeDevice(ctx context.Context, showCode func(verificationURL, code string)) (UserAPICredential, error) {
	base, err := deviceLoginURL(c.BaseURL)
	if err != nil {
		return UserAPICredential{}, err
	}
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return UserAPICredential{}, err
	}
	publicKey, err := x509.MarshalPKIXPublicKey(&privateKey.PublicKey)
	if err != nil {
		return UserAPICredential{}, err
	}
	clientID, nonce := rand.Text(), rand.Text()
	data, err := c.requestJSONContext(ctx, http.MethodPost, deviceRequestPath, JSON{
		"application_name": "Termcourse",
		"client_id":        clientID,
		"nonce":            nonce,
		"padding":          "oaep",
		"public_key":       string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicKey})),
		"scopes":           "write,session_info",
	})
	if err != nil {
		return UserAPICredential{}, err
	}
	code, userCode := String(data["device_code"]), String(data["user_code"])
	verificationURL, err := url.Parse(String(data["verification_uri"]))
	expires, interval := Int(data["expires_in"]), Int(data["interval"])
	if err != nil || !deviceCode.MatchString(code) || !deviceUserCode.MatchString(userCode) ||
		expires <= 0 || expires > 86400 || interval <= 0 || interval > expires ||
		verificationURL.User != nil || webOrigin(verificationURL) != webOrigin(base) ||
		verificationURL.Path != "/user-api-key/activate" || verificationURL.RawQuery != "" || verificationURL.Fragment != "" {
		return UserAPICredential{}, ErrDeviceInvalid
	}
	ctx, cancel := context.WithTimeoutCause(ctx, time.Duration(expires)*time.Second, ErrDeviceExpired)
	defer cancel()
	showCode(verificationURL.String(), userCode)
	encrypted, err := c.pollDeviceApproval(ctx, code, time.Duration(interval)*time.Second)
	if err != nil {
		return UserAPICredential{}, err
	}
	return decodeDeviceApproval(privateKey, encrypted, clientID, nonce)
}

func (c *Client) pollDeviceApproval(ctx context.Context, code string, interval time.Duration) (string, error) {
	delay := interval
	for {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", context.Cause(ctx)
		case <-timer.C:
		}
		response, err := c.requestJSONContext(ctx, http.MethodPost, devicePollPath, JSON{"device_code": code})
		if ctx.Err() != nil {
			return "", context.Cause(ctx)
		}
		delay = interval
		if err != nil {
			var httpErr *HTTPError
			if errors.As(err, &httpErr) && httpErr.Status == http.StatusTooManyRequests {
				limit, _ := httpErr.RateLimit()
				if limit.TimingProvided && limit.ServerTimeLeft == "" {
					delay = max(interval, time.Until(limit.RetryAt))
					continue
				}
			}
			return "", err
		}
		switch response["status"] {
		case "authorization_pending":
			continue
		case "authorized":
			return String(response["payload"]), nil
		case "access_denied":
			return "", ErrDeviceDenied
		case "expired_token":
			return "", ErrDeviceExpired
		default:
			return "", ErrDeviceInvalid
		}
	}
}

func decodeDeviceApproval(privateKey *rsa.PrivateKey, encrypted, clientID, nonce string) (UserAPICredential, error) {
	ciphertext, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return UserAPICredential{}, ErrDeviceInvalid
	}
	plaintext, err := rsa.DecryptOAEP(sha1.New(), rand.Reader, privateKey, ciphertext, nil)
	if err != nil {
		return UserAPICredential{}, ErrDeviceInvalid
	}
	var approval struct {
		UserAPICredential
		Nonce string `json:"nonce"`
	}
	if err := json.Unmarshal(plaintext, &approval); err != nil || !printableToken(approval.Key) ||
		subtle.ConstantTimeCompare([]byte(approval.Nonce), []byte(nonce)) != 1 {
		return UserAPICredential{}, ErrDeviceInvalid
	}
	approval.ClientID = clientID
	return approval.UserAPICredential, nil
}

func printableToken(value string) bool {
	return value != "" && strings.IndexFunc(value, func(r rune) bool { return r <= ' ' || r >= 127 }) == -1
}

func deviceLoginURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil {
		return nil, ErrDeviceInsecureURL
	}
	ip := net.ParseIP(parsed.Hostname())
	local := strings.EqualFold(parsed.Hostname(), "localhost") || ip.IsLoopback()
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && local) {
		return nil, ErrDeviceInsecureURL
	}
	return parsed, nil
}

func webOrigin(u *url.URL) string {
	host := strings.ToLower(u.Host)
	switch u.Scheme {
	case "https":
		host = strings.TrimSuffix(host, ":443")
	case "http":
		host = strings.TrimSuffix(host, ":80")
	}
	return u.Scheme + "://" + host
}
