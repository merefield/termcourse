package ui

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

var discourseQuoteOpen = regexp.MustCompile(`(?i)^\[quote(?:="([^"]*)"|=([^\]\s]+))?(?:\s+ai)?\]$`)

type discourseQuoteTag struct {
	author string
	close  bool
}

// Discourse writes attributed quotes as paired BBCode lines. Convert complete
// pairs to Markdown blockquotes so body formatting still goes through Goldmark.
func normalizeDiscourseQuotes(value string) string {
	if !strings.Contains(value, "[") || !strings.Contains(strings.ToLower(value), "[/quote]") {
		return value
	}
	// Find delimiters before interpreting Markdown structure. Goldmark can
	// otherwise attach a closing tag to the final list item or table row.
	lines := strings.Split(value, "\n")
	tags := make(map[int]discourseQuoteTag)
	offset := 0
	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		if len(line)-len(trimmed) <= 3 {
			trimmed = strings.TrimRight(trimmed, " \t\r")
			if strings.EqualFold(trimmed, "[/quote]") {
				tags[offset] = discourseQuoteTag{close: true}
			} else if match := discourseQuoteOpen.FindStringSubmatch(trimmed); match != nil {
				tags[offset] = discourseQuoteTag{author: discourseQuoteAuthor(match[1] + match[2])}
			}
		}
		offset += len(line) + 1
	}
	source := []byte(value)
	doc := markdownParser.Parse(text.NewReader(source))
	lineStart := func(pos int) int { return bytes.LastIndexByte(source[:pos], '\n') + 1 }
	// Use the AST only to exclude literal regions, whose bracketed text
	// should stay visible even when it resembles a quote delimiter.
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.CodeBlock, *ast.FencedCodeBlock, *ast.HTMLBlock:
			for i := range n.Lines().Len() {
				delete(tags, lineStart(n.Lines().At(i).Start))
			}
			return ast.WalkSkipChildren, nil
		case *ast.CodeSpan:
			for child := n.FirstChild(); child != nil; child = child.NextSibling() {
				if literal, ok := child.(*ast.Text); ok {
					delete(tags, lineStart(literal.Segment.Start))
				}
			}
		}
		return ast.WalkContinue, nil
	})

	pairs := make(map[int]discourseQuoteTag)
	type opener struct {
		line int
		tag  discourseQuoteTag
	}
	var pending []opener
	offset = 0
	for i, line := range lines {
		tag, found := tags[offset]
		offset += len(line) + 1
		if !found {
			continue
		}
		if !tag.close {
			pending = append(pending, opener{i, tag})
			if len(pending) > 16 {
				return value
			}
		} else if len(pending) > 0 {
			start := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			pairs[start.line], pairs[i] = start.tag, tag
		}
	}
	if len(pairs) == 0 {
		return value
	}

	result := make([]string, 0, len(lines))
	depth := 0
	for i, line := range lines {
		tag, matched := pairs[i]
		switch {
		case !matched:
			result = append(result, strings.Repeat("> ", depth)+line)
		case tag.close:
			depth--
			result = append(result, strings.TrimRight(strings.Repeat("> ", depth), " "))
		default:
			result = append(result, strings.TrimRight(strings.Repeat("> ", depth), " "))
			depth++
			if title := quoteTitle(tag.author); title != "" {
				prefix := strings.Repeat("> ", depth)
				result = append(result, prefix+title, strings.TrimRight(prefix, " "))
			}
		}
	}
	return strings.Join(result, "\n")
}

func discourseQuoteAuthor(info string) string {
	fields := strings.Split(info, ",")
	for i, field := range fields[1:] {
		key, _, _ := strings.Cut(strings.TrimSpace(field), ":")
		switch key {
		case "topic", "post", "full", "username":
			return strings.Join(fields[:i+1], ",")
		}
	}
	return info
}

func quoteTitle(author string) string {
	author = strings.Join(strings.Fields(author), " ")
	if author == "" {
		return ""
	}
	return "**" + cookedLiteral.Replace(author) + ":**"
}
