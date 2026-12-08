package app

import (
	"time"

	"github.com/merefield/termcourse/internal/discourse"
	"github.com/merefield/termcourse/internal/ui"
)

func authErrorDetail(locale string, err error) string {
	detail := discourse.AuthErrorSummary(err)
	if limit, ok := discourse.AuthRateLimit(err); ok {
		// Free-form response text can contain private authentication data.
		if limit.ServerTimeLeft != "" {
			limit.ServerTimeLeft = ""
			limit.TimingProvided = false
		}
		detail += "\n" + ui.RateLimitRetryMessage(limit, locale, time.Now())
	}
	return detail
}
