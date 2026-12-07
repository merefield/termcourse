package app

import (
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/merefield/termcourse/internal/discourse"
)

func TestSecretCodePromptMasksTypingAndPasting(t *testing.T) {
	var model tea.Model = newSecretPrompt("Code:", promptDots)
	for _, step := range []struct {
		input tea.Msg
		dots  string
	}{
		{tea.KeyPressMsg{Code: '0', Text: "0"}, "•"},
		{tea.PasteMsg{Content: "01234"}, "••••••"},
		{tea.KeyPressMsg{Code: tea.KeyBackspace}, "•••••"},
		{tea.KeyPressMsg{Code: '5', Text: "5"}, "••••••"},
	} {
		model, _ = model.Update(step.input)
		if got := strings.TrimSpace(ansi.Strip(model.View().Content)); got != "Code: "+step.dots {
			t.Fatalf("prompt view = %q, want %q", got, "Code: "+step.dots)
		}
	}
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	result := model.(secretPrompt)
	if !result.submitted || result.input.Value() != "001235" {
		t.Fatal("the edited code, including its leading zeroes, was not submitted")
	}
}

func TestHiddenPromptDoesNotDisplaySecretLength(t *testing.T) {
	var model tea.Model = newSecretPrompt("Secret:", promptHidden)
	emptyView := model.View().Content
	model, _ = model.Update(tea.PasteMsg{Content: "password-or-backup"})
	if view := model.View(); view.Content != emptyView || view.Cursor != nil {
		t.Fatal("the hidden prompt changed after a secret was pasted")
	}
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	result := model.(secretPrompt)
	if !result.submitted || result.input.Value() != "password-or-backup" {
		t.Fatal("the hidden input was not submitted")
	}
}

func TestSecretPromptCancellationDiscardsInput(t *testing.T) {
	var model tea.Model = newSecretPrompt("Code:", promptDots)
	model, _ = model.Update(tea.PasteMsg{Content: "012345"})
	model, cmd := model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	result := model.(secretPrompt)
	if cmd == nil || result.submitted || result.input.Value() != "" {
		t.Fatal("cancellation left secret input available to submit")
	}
}

func TestSecondFactorPromptUsesDotsOnlyForTOTP(t *testing.T) {
	for _, test := range []struct {
		login  discourse.JSON
		method int
		echo   promptEcho
		label  string
	}{
		{discourse.JSON{"totp_enabled": true}, 1, promptDots, "Enter 2FA code:"},
		{discourse.JSON{"backup_codes_enabled": true}, 2, promptHidden, "Enter backup code:"},
	} {
		_, method := promptSecondFactor(test.login, io.Discard, "en", func(label string, echo promptEcho) string {
			if label != test.label || echo != test.echo {
				t.Fatalf("method %d prompt = %q in mode %d", test.method, label, echo)
			}
			return "test-code"
		})
		if method != test.method {
			t.Fatalf("method = %d, want %d", method, test.method)
		}
	}
}
