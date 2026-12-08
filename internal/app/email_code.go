package app

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/merefield/termcourse/internal/discourse"
	"github.com/merefield/termcourse/internal/i18n"
	"github.com/merefield/termcourse/internal/ui"
)

func signInWithEmailCode(client *discourse.Client, in *os.File, out io.Writer, locale, email string) (discourse.JSON, error) {
	reader := bufio.NewReader(in)
	ask := func(label string, echo promptEcho) string { return readPrompt(in, reader, out, label, echo) }
	authError := func(key string) error { return errors.New(i18n.Tr(locale, "cli.email_login."+key)) }
	stageError := func(key string, err error) error {
		detail := discourse.AuthErrorSummary(err)
		var httpErr *discourse.HTTPError
		if errors.As(err, &httpErr) {
			if limit, ok := httpErr.RateLimit(); ok {
				// Sign-in diagnostics only display parsed timing. The server's
				// free-form text could include private authentication data.
				if limit.ServerTimeLeft != "" {
					limit.ServerTimeLeft = ""
					limit.TimingProvided = false
				}
				detail += "\n" + ui.RateLimitRetryMessage(limit, locale, time.Now())
			}
		}
		return fmt.Errorf("%s: %s", i18n.Tr(locale, "cli.email_login."+key), detail)
	}
	if email == "" {
		email = ask(i18n.Tr(locale, "cli.email_login.address"), promptPlain)
	}
	if email == "" {
		return nil, authError("address_required")
	}
	response, err := client.RequestEmailLoginCode(email)
	if err != nil {
		var httpErr *discourse.HTTPError
		if errors.As(err, &httpErr) && (httpErr.Status == http.StatusNotFound || httpErr.Status == http.StatusForbidden) {
			return nil, stageError("unavailable", err)
		}
		return nil, stageError("request", err)
	}
	if response["success"] != "OK" && response["success"] != true {
		return nil, authError("unavailable")
	}

	code := ask(i18n.Tr(locale, "cli.email_login.code"), promptDots)
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return nil, authError("code_format")
	}
	login, err := client.VerifyEmailLoginCode(email, code, "", 0)
	if err != nil {
		return nil, stageError("verify", err)
	}
	if discourse.Bool(login["second_factor_required"]) {
		if discourse.Bool(login["security_key_required"]) &&
			!discourse.Bool(login["totp_enabled"]) && !discourse.Bool(login["backup_codes_enabled"]) {
			return nil, authError("browser")
		}
		secondFactor, method := promptSecondFactor(login, out, locale, ask)
		if secondFactor == "" {
			return nil, authError("rejected")
		}
		login, err = client.VerifyEmailLoginCode(email, code, secondFactor, method)
		if err != nil {
			return nil, stageError("verify", err)
		}
	}
	if discourse.Bool(login["signup_details_required"]) || discourse.Bool(login["username_required"]) ||
		discourse.Bool(login["user_fields_required"]) || discourse.Bool(login["name_required"]) ||
		discourse.Bool(login["pending_approval"]) {
		return nil, authError("browser")
	}
	if discourse.Bool(login["second_factor_required"]) || login["failed"] != nil || discourse.LoginResponseSummary(login) != "" {
		return nil, authError("rejected")
	}
	current, err := client.CurrentUser()
	if err != nil {
		return nil, stageError("verify", err)
	}
	if discourse.String(discourse.Map(current["current_user"])["username"]) == "" {
		return nil, authError("no_session")
	}
	return current, nil
}
