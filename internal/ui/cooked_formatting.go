package ui

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// Restore formatting inside cooked quotes before passing them to the Markdown
// renderer. Other cooked prose still uses the plain-text fallback.
func (c *cookedText) renderFormatting(n *html.Node, base *url.URL) bool {
	var marker string
	switch n.Data {
	case "strong", "b":
		marker = "**"
	case "em", "i":
		marker = "*"
	case "s", "del", "strike":
		marker = "~~"
	case "code":
		code := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(cookedCodeText(n))
		if code != "" {
			fence := cookedCodeFence(code, 1)
			if strings.TrimSpace(code) != "" {
				code = " " + code + " "
			}
			// Glamour decodes entities in code spans. Encode pipes as well so
			// GFM does not split a code span at a pipe inside a table cell.
			code = strings.NewReplacer("&", "&amp;", "|", "&#124;").Replace(code)
			c.write(fence + code + fence)
		}
		return true
	case "pre":
		code := strings.TrimSuffix(cookedCodeText(n), "\n")
		fence := cookedCodeFence(code, 3)
		c.breaks = max(c.breaks, 2)
		c.write(fence + "\n" + code + "\n" + fence)
		c.breaks = 2
		return true
	case "table":
		c.breaks = max(c.breaks, 2)
		c.write(cookedTable(n, base))
		c.breaks = 2
		return true
	default:
		return false
	}
	body := cookedText{rich: true}
	body.children(n, base)
	c.space = c.space || body.leadingSpace
	if body.Len() != 0 {
		c.write(marker + body.String() + marker)
	}
	c.space = c.space || body.space
	c.breaks = max(c.breaks, body.breaks)
	return true
}

func cookedCodeText(n *html.Node) string {
	var out strings.Builder
	var visit func(*html.Node)
	visit = func(node *html.Node) {
		if node.Type == html.TextNode {
			out.WriteString(node.Data)
			return
		}
		switch node.Data {
		case "br":
			out.WriteByte('\n')
			return
		case "head", "script", "style", "template":
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(n)
	return out.String()
}

func cookedCodeFence(code string, minimum int) string {
	longest, run := 0, 0
	for _, ch := range code {
		if ch == '\x60' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("\x60", max(minimum, longest+1))
}

func cookedTable(table *html.Node, base *url.URL) string {
	var rows [][]string
	var hasHeader bool
	columns := 0
	appendRow := func(row *html.Node) {
		var cells []string
		for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
			if cell.Type != html.ElementNode || (cell.Data != "th" && cell.Data != "td") {
				continue
			}
			if len(rows) == 0 && cell.Data == "th" {
				hasHeader = true
			}
			body := cookedText{rich: true}
			body.children(cell, base)
			cells = append(cells, strings.TrimSpace(strings.ReplaceAll(body.String(), "\n", " ")))
		}
		if len(cells) != 0 {
			rows = append(rows, cells)
			columns = max(columns, len(cells))
		}
	}
	for n := table.FirstChild; n != nil; n = n.NextSibling {
		switch n.Data {
		case "tr":
			appendRow(n)
		case "thead", "tbody", "tfoot":
			for row := n.FirstChild; row != nil; row = row.NextSibling {
				if row.Data == "tr" {
					appendRow(row)
				}
			}
		}
	}
	if len(rows) == 0 {
		return ""
	}
	var lines []string
	if !hasHeader {
		lines = append(lines, "|"+strings.Repeat("   |", columns), "|"+strings.Repeat(" --- |", columns))
	}
	for i, cells := range rows {
		lines = append(lines, "| "+strings.Join(cells, " | ")+" |"+strings.Repeat("   |", columns-len(cells)))
		if i == 0 && hasHeader {
			lines = append(lines, "|"+strings.Repeat(" --- |", columns))
		}
	}
	return strings.Join(lines, "\n")
}
