package ui

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/merefield/termcourse/internal/discourse"
)

func TestPostBlockUsesCookedFallbackInEitherMode(t *testing.T) {
	const base = "https://forum.example"
	const target = base + "/guide_(v2)?a=1&b=2"
	for _, mode := range []struct {
		name      string
		anonymous bool
	}{{"guest", true}, {"logged-in", false}} {
		t.Run(mode.name, func(t *testing.T) {
			u := New(nil, Options{BaseURL: base, Anonymous: mode.anonymous, Theme: testTheme(), Output: &bytes.Buffer{}})
			u.linksEnabled = true
			post := discourse.JSON{
				"username": "reader",
				"cooked": `<p><a href="/guide_(v2)?a=1&amp;b=2">Read [the guide]</a><br>Second line</p>
<p>New paragraph &amp; details</p><script>not visible</script>`,
			}
			lines := u.postBlock(post, true, 100)
			body := ansi.Strip(strings.Join(lines[1:], "\n"))
			body = strings.ReplaceAll(body, "\n  ", "\n")
			if !strings.Contains(body, "Read [the guide]") ||
				!strings.Contains(body, "\nSecond line\n\nNew paragraph & details") ||
				strings.Contains(body, "not visible") {
				t.Fatalf("unexpected cooked post: %q", body)
			}
			found := false
			for _, line := range lines[1:] {
				for col := 0; col < visibleWidth(line); col++ {
					if webLinkAt(line, col, 0) == target {
						found = true
					}
				}
			}
			if !found {
				t.Fatalf("cooked post lost link to %q: %q", target, lines)
			}

			u.linksEnabled = false
			lines = u.postBlock(post, true, 100)
			if rendered := strings.Join(lines[1:], "\n"); !strings.Contains(ansi.Strip(rendered), target) ||
				strings.Contains(rendered, "\x1b]8;") {
				t.Fatalf("non-clickable destination not preserved: %q", rendered)
			}

			post["raw"] = "**Original Markdown**"
			lines = u.postBlock(post, true, 100)
			body = ansi.Strip(strings.Join(lines[1:], "\n"))
			if !strings.Contains(body, "Original Markdown") || strings.Contains(body, "Second line") {
				t.Fatalf("original Markdown did not take precedence: %q", body)
			}
		})
	}
}

func TestCookedFallbackLeavesNonWebLinksAsText(t *testing.T) {
	const cooked = `<p><a href="file:///tmp/example">Local file</a> and <a href="mailto:user@example.com">Mail</a></p>`
	if got := cookedMarkdown(cooked, "https://forum.example"); got != "Local file and Mail" {
		t.Fatalf("unexpected cooked fallback: %q", got)
	}
}
