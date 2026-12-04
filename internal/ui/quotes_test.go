package ui

import (
	"bytes"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/merefield/termcourse/internal/discourse"
)

func TestDiscoursePostQuotesShowAttributionAndKeepBodyFormatting(t *testing.T) {
	t.Setenv("TERMCOURSE_COLOR_MODE", "truecolor")
	t.Setenv("TERMCOURSE_IMAGES", "0")
	style := NewStyle(testTheme(), &bytes.Buffer{})
	u := &UI{style: style, linksEnabled: true}
	const target = "https://example.com/source"
	source := "Before\n[quote=\"Sam, Jr, post:3, topic:19, username:sam\"]\n**Quoted** [link](" + target + ")\n" +
		"[quote=\"lee, post:2, topic:19\"]\nNested quote\n[/quote]\n[/quote]\nAfter"
	lines := u.postBlock(discourse.JSON{"username": "reader", "raw": source}, true, 31)[1:]
	plain := stripANSI(strings.Join(lines, "\n"))
	for _, want := range []string{"Before", "┃ Sam, Jr:", "┃ Quoted", "┃ ┃ lee:", "Nested quote", "After"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("missing %q in %q", want, plain)
		}
	}
	if strings.Contains(plain, "[quote") || strings.Contains(plain, "topic:19") {
		t.Fatalf("displayed Discourse quote markup: %q", plain)
	}
	var clickable bool
	for _, line := range lines {
		if visibleWidth(line) > 28 {
			t.Fatalf("quote exceeded the available width: %q", line)
		}
		if strings.HasPrefix(stripANSI(line), "┃ Sam") {
			cells := backgroundTestLines(line)[0]
			assertBackground(t, cells[0].Style.Bg, style.input.GetBackground())
			if cells[2].Style.Attrs&uv.AttrBold == 0 {
				t.Fatal("quote attribution is not bold")
			}
		}
		for col := 0; col < visibleWidth(line); col++ {
			clickable = clickable || webLinkAt(line, col, 0) == target
		}
	}
	if !clickable {
		t.Fatal("quote lost its web link")
	}
}

func TestDiscourseQuoteMarkupInCodeStaysLiteral(t *testing.T) {
	for _, source := range []string{
		"```text\n[quote=\"sam\"]\nExample\n[/quote]\n```",
		"`begin\n[quote=\"sam\"]\n[/quote]\nend`",
		"[quote=\"sam\"]\nNo closing tag",
	} {
		if got := normalizeDiscourseQuotes(source); got != source {
			t.Fatalf("rewrote literal quote markup: %q", got)
		}
	}
}

func TestDiscourseQuoteClosingTagAfterMarkdownBlock(t *testing.T) {
	for _, block := range []struct {
		name, source string
	}{
		{"numbered list", "1. First item\n2. Second item"},
		{"table", "| Name | Total |\n| --- | ---: |\n| Ada | 2 |"},
	} {
		t.Run(block.name, func(t *testing.T) {
			source := "[quote=\"sam, post:60, topic:414624\"]\n" + block.source + "\n[/quote]\n\nReply."
			style := NewStyle(testTheme(), &bytes.Buffer{})
			lines := markdownLines(source, 40, false, style)
			plain := stripANSI(strings.Join(lines, "\n"))
			if !strings.Contains(plain, "┃ sam:") || strings.Contains(plain, "[/quote]") ||
				!strings.HasSuffix(strings.Join(strings.Fields(plain), " "), "Reply.") ||
				strings.HasPrefix(strings.TrimSpace(stripANSI(lines[len(lines)-1])), "┃") {
				t.Fatalf("quote closed in the wrong place: %q", plain)
			}
			if block.name == "numbered list" && !strings.Contains(plain, "┃ 1. First item") {
				t.Fatalf("quoted list lost its numbering: %q", plain)
			}
			if block.name == "table" && !strings.Contains(plain, "┃ ─") {
				t.Fatalf("quoted table lost its header rule: %q", plain)
			}
		})
	}
}

func TestCookedDiscourseQuoteRetainsAuthorAndBody(t *testing.T) {
	const cooked = `<aside class="quote no-group" data-username="sam" data-display-name="Sam Example">
<div class="title">Duplicate attribution</div><blockquote><p>Quoted prose.</p></blockquote>
</aside><p>Reply.</p>`
	u := &UI{style: NewStyle(testTheme(), &bytes.Buffer{})}
	lines := u.postBlock(discourse.JSON{"username": "reader", "cooked": cooked}, true, 40)
	plain := stripANSI(strings.Join(lines[1:], "\n"))
	if !strings.Contains(plain, "┃ Sam Example:") || !strings.Contains(plain, "┃ Quoted prose.") ||
		!strings.Contains(plain, "Reply.") || strings.Contains(plain, "Duplicate attribution") {
		t.Fatalf("unexpected cooked quote: %q", plain)
	}
}

func TestCookedQuotePreservesFormattingAndTables(t *testing.T) {
	const cooked = `<aside class="quote" data-username="sam"><blockquote>
<p><strong>Bold</strong> and <em>italic</em> with <code>a&#96;b</code>.</p>
<pre><code>first line
  second line</code></pre>
<table><thead><tr><th>Name</th><th>Total</th></tr></thead>
<tbody><tr><td><code>A|B</code></td><td>2</td></tr></tbody></table>
</blockquote></aside><p>Reply.</p>`
	u := &UI{style: NewStyle(testTheme(), &bytes.Buffer{})}
	lines := u.postBlock(discourse.JSON{"username": "reader", "cooked": cooked}, true, 50)[1:]
	frame := strings.Join(lines, "\n")
	plain := stripANSI(frame)
	for _, want := range []string{"┃ Bold and italic with a`b.", "first line", "  second line", "┃ Name ", "┃ ─", "┃ A|B ", "Reply."} {
		if !strings.Contains(plain, want) {
			t.Fatalf("missing %q in rendered cooked quote: %q", want, plain)
		}
	}
	for text, want := range map[string]uint8{"Bold": uv.AttrBold, "italic": uv.AttrItalic, "a`b": uv.AttrReverse, "A|B": uv.AttrReverse} {
		found := false
		for _, row := range backgroundTestLines(frame) {
			var line strings.Builder
			for _, cell := range row {
				if cell.Style.Attrs&want != 0 {
					line.WriteString(cell.Content)
				} else {
					line.WriteByte(' ')
				}
			}
			found = found || strings.Contains(line.String(), text)
		}
		if !found {
			t.Errorf("%q did not retain style %v", text, want)
		}
	}
}
