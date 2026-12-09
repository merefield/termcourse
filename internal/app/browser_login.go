package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/merefield/termcourse/internal/discourse"
	"github.com/merefield/termcourse/internal/i18n"
)

var errBrowserSession = errors.New("no authenticated user for browser sign-in")

func browserCredentialPath(baseURL string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	origin := sha256.Sum256([]byte(strings.ToLower(baseURL)))
	return filepath.Join(dir, "termcourse", "browser-login", fmt.Sprintf("%x.json", origin)), nil
}

func hasBrowserCredential(baseURL string) bool {
	path, err := browserCredentialPath(baseURL)
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

func readBrowserCredential(path string) (discourse.UserAPICredential, error) {
	var credential discourse.UserAPICredential
	info, err := os.Lstat(path)
	if err != nil {
		return credential, err
	}
	if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
		return credential, errors.New("browser credential file is not private")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return credential, err
	}
	err = json.Unmarshal(body, &credential)
	return credential, err
}

func saveBrowserCredential(path string, credential discourse.UserAPICredential) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".browser-key-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(credential)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func signInWithBrowser(baseURL, locale string, out, stderr io.Writer, debug bool) (*discourse.Client, discourse.JSON, error) {
	path, err := browserCredentialPath(baseURL)
	if err != nil {
		return nil, nil, errors.New(i18n.Tr(locale, "cli.browser_login.cache_read"))
	}
	credential, err := readBrowserCredential(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, errors.New(i18n.Tr(locale, "cli.browser_login.cache_read"))
	}
	if err == nil && (credential.ExpiresAt.IsZero() || time.Now().Before(credential.ExpiresAt)) {
		client, current, err := browserCurrentUser(baseURL, credential, debug)
		if err == nil {
			return client, current, nil
		}
		if !browserCredentialRejected(err) {
			return nil, nil, browserLoginError(locale, err)
		}
	}

	client, err := discourse.NewClient(baseURL, "", "")
	if err != nil {
		return nil, nil, browserLoginError(locale, err)
	}
	client.SetDebug(debug)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	credential, err = client.AuthorizeDevice(ctx, func(verificationURL, code string) {
		fmt.Fprintln(out, i18n.Tr(locale, "cli.browser_login.approve", "url", verificationURL, "code", code))
	})
	if err != nil {
		return nil, nil, browserLoginError(locale, err)
	}
	client, current, err := browserCurrentUser(baseURL, credential, debug)
	// Keep an approved key across a temporary validation error, such as a 429.
	if !browserCredentialRejected(err) {
		if saveErr := saveBrowserCredential(path, credential); saveErr != nil {
			fmt.Fprintln(stderr, i18n.Tr(locale, "cli.browser_login.cache_write"))
		}
	}
	if err != nil {
		return nil, nil, browserLoginError(locale, err)
	}
	return client, current, nil
}

func browserCredentialRejected(err error) bool {
	var httpErr *discourse.HTTPError
	return errors.Is(err, errBrowserSession) ||
		(errors.As(err, &httpErr) && (httpErr.Status == http.StatusUnauthorized || httpErr.Status == http.StatusForbidden))
}

func browserCurrentUser(baseURL string, credential discourse.UserAPICredential, debug bool) (*discourse.Client, discourse.JSON, error) {
	client, err := discourse.NewUserAPIClient(baseURL, credential)
	if err != nil {
		return nil, nil, err
	}
	client.SetDebug(debug)
	current, err := client.CurrentUser()
	if err != nil {
		return nil, nil, err
	}
	if discourse.String(discourse.Map(current["current_user"])["username"]) == "" {
		return nil, nil, errBrowserSession
	}
	return client, current, nil
}

func browserLoginError(locale string, err error) error {
	var key string
	var httpErr *discourse.HTTPError
	switch {
	case errors.Is(err, discourse.ErrDeviceInsecureURL):
		key = "https"
	case errors.Is(err, discourse.ErrDeviceInvalid):
		key = "invalid"
	case errors.Is(err, discourse.ErrDeviceDenied):
		key = "denied"
	case errors.Is(err, discourse.ErrDeviceExpired):
		key = "expired"
	case errors.Is(err, context.Canceled):
		key = "cancelled"
	case errors.Is(err, errBrowserSession):
		key = "no_session"
	case errors.As(err, &httpErr) && (httpErr.Status == http.StatusNotFound || httpErr.Status == http.StatusMethodNotAllowed):
		key = "unsupported"
	default:
		return errors.New(authErrorDetail(locale, err))
	}
	return errors.New(i18n.Tr(locale, "cli.browser_login."+key))
}
