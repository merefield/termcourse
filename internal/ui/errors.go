package ui

import (
	"errors"
	"math"
	"strings"
	"time"

	"github.com/merefield/termcourse/internal/discourse"
	"github.com/merefield/termcourse/internal/i18n"
)

func (u *UI) showError(err error) bool {
	if err == nil {
		return true
	}
	previousLock := u.navigationLocked
	u.navigationLocked = true
	defer func() { u.navigationLocked = previousLock }()
	message := u.errorMessage(err, time.Now())
	width, height := u.terminal.Size()
	u.resetMouseLayout()
	header := u.navigationHeader(
		u.t("ui.errors.title"), u.activePrimary, u.activeContext, u.activeContextValue, u.activePeriod,
		nil, width, height,
	)
	screen, pane := u.mainPane(header, width, height, 1)
	lines := wrapLines(strings.TrimSpace(message), max(pane.width, 1), u.linksEnabled)
	if len(lines) > pane.height && pane.height > 0 {
		lines = append(lines[:pane.height-1], truncate(u.t("ui.scroll.more_below"), max(pane.width, 1)))
	}
	u.drawMainPane(screen, pane, lines)

	u.placeControlsFooter(screen, u.t("ui.controls.continue"), width)
	u.renderer.Render(screen, width, height, "error", -1, -1, true)
	key, readErr := u.readKey(24 * time.Hour)
	return readErr == nil && key != "q"
}

func (u *UI) errorMessage(err error, now time.Time) string {
	message := err.Error()
	var httpErr *discourse.HTTPError
	if !errors.As(err, &httpErr) {
		return message
	}
	message = discourse.ErrorMessage(httpErr.Body)
	limit, ok := httpErr.RateLimit()
	if !ok {
		return message
	}
	message += "\n\n" + RateLimitRetryMessage(limit, u.locale, now)
	if u.debug && limit.Code != "" {
		message += "\n" + u.t("ui.errors.rate_limit_code", "code", limit.Code)
	}
	return message
}

// RateLimitRetryMessage formats retry guidance for both sign-in and the topic UI.
func RateLimitRetryMessage(limit discourse.RateLimitInfo, locale string, now time.Time) string {
	remaining := limit.RetryAt.Sub(now)
	switch {
	case limit.Wait > 0 && remaining > 0:
		return i18n.Tr(locale,
			"ui.errors.rate_limit_retry",
			"duration", retryDuration(locale, remaining),
			"time", limit.RetryAt.Local().Format("15:04:05"),
		)
	case limit.ServerTimeLeft != "":
		return i18n.Tr(locale, "ui.errors.rate_limit_retry_server", "duration", limit.ServerTimeLeft)
	case limit.TimingProvided:
		return i18n.Tr(locale, "ui.errors.rate_limit_retry_now")
	default:
		return i18n.Tr(locale, "ui.errors.rate_limit_retry_unknown")
	}
}

func retryDuration(locale string, duration time.Duration) string {
	seconds := max(int(math.Ceil(duration.Seconds())), 1)
	parts := make([]string, 0, 2)
	units := []struct {
		seconds int
		key     string
	}{
		{24 * 60 * 60, "ui.time.days"},
		{60 * 60, "ui.time.hours"},
		{60, "ui.time.minutes"},
		{1, "ui.time.seconds"},
	}
	for _, unit := range units {
		if seconds < unit.seconds {
			continue
		}
		count := seconds / unit.seconds
		seconds %= unit.seconds
		parts = append(parts, i18n.Tr(locale, unit.key, "count", count))
		if len(parts) == 2 {
			break
		}
	}
	return strings.Join(parts, " ")
}
