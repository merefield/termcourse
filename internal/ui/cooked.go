package ui

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// cookedMarkdown keeps the visible prose, block boundaries and web links in a
// server-rendered post when its original Markdown is unavailable.
func cookedMarkdown(cooked, baseURL string) string {
	doc, err := html.Parse(strings.NewReader(cooked))
	if err != nil {
		return ""
	}
	base, _ := url.Parse(baseURL)
	var out cookedText
	out.render(doc, base)
	return strings.TrimSpace(out.String())
}

type cookedText struct {
	strings.Builder
	rich         bool
	space        bool
	leadingSpace bool
	breaks       int
}

func (c *cookedText) write(value string) {
	if value == "" {
		return
	}
	if c.Len() == 0 {
		c.leadingSpace = c.space
	} else {
		if c.breaks > 0 {
			c.WriteString(strings.Repeat("\n", c.breaks))
		} else if c.space {
			c.WriteByte(' ')
		}
	}
	c.WriteString(value)
	c.space, c.breaks = false, 0
}

func (c *cookedText) text(value string) {
	// HTML collapses ASCII whitespace in normal prose. Escape Markdown
	// punctuation so visible text is not reinterpreted as markup.
	for start := 0; start < len(value); {
		if strings.IndexByte(" \t\r\n\f", value[start]) >= 0 {
			c.space = true
			start++
			continue
		}
		end := strings.IndexAny(value[start:], " \t\r\n\f")
		if end < 0 {
			end = len(value) - start
		}
		c.write(cookedLiteral.Replace(value[start : start+end]))
		start += end
	}
}

var cookedLiteral = strings.NewReplacer(
	"\\", "\\\\", "<", "\\<", ">", "\\>",
	"*", "\\*", "_", "\\_", "`", "\\`", "~", "\\~", "[", "\\[", "]", "\\]",
	"#", "\\#", "!", "\\!", "+", "\\+", "-", "\\-", ".", "\\.", ")", "\\)", "|", "\\|",
)

func (c *cookedText) render(n *html.Node, base *url.URL) {
	if n.Type == html.TextNode {
		c.text(n.Data)
		return
	}
	breaks := 0
	if n.Type == html.ElementNode {
		if c.rich && c.renderFormatting(n, base) {
			return
		}
		switch n.Data {
		case "head", "script", "style", "template":
			return
		case "br":
			c.breaks = max(c.breaks, 1)
			return
		case "li", "tr":
			breaks = 1
		case "p", "div", "pre", "ul", "ol", "hr", "h1", "h2", "h3", "h4", "h5", "h6":
			breaks = 2
		case "blockquote":
			c.quote(n, base, "")
			return
		case "aside":
			if quote, author := cookedQuote(n); quote != nil {
				c.quote(quote, base, author)
				return
			}
		case "a":
			if target := cookedLink(n, base); target != "" {
				label := cookedText{rich: c.rich}
				label.children(n, base)
				text := strings.Join(strings.Fields(label.String()), " ")
				if text == "" {
					text = cookedLiteral.Replace(target)
				}
				if c.rich {
					c.space = c.space || label.leadingSpace
					target = strings.ReplaceAll(target, "|", "%7C")
				}
				c.write("[" + text + "](<" + target + ">)")
				c.space = label.space
				return
			}
		}
	}
	c.breaks = max(c.breaks, breaks)
	c.children(n, base)
	c.breaks = max(c.breaks, breaks)
}

func (c *cookedText) quote(node *html.Node, base *url.URL, author string) {
	body := cookedText{rich: true}
	body.children(node, base)
	content := strings.TrimSpace(body.String())
	if title := quoteTitle(author); title != "" {
		content = title + "\n\n" + content
	}
	c.breaks = max(c.breaks, 2)
	c.write("> " + strings.ReplaceAll(content, "\n", "\n> "))
	c.breaks = 2
}

func cookedQuote(aside *html.Node) (*html.Node, string) {
	var class, username, displayName string
	for _, attr := range aside.Attr {
		switch attr.Key {
		case "class":
			class = attr.Val
		case "data-username":
			username = attr.Val
		case "data-display-name":
			displayName = attr.Val
		}
	}
	for _, name := range strings.Fields(class) {
		if name != "quote" {
			continue
		}
		for child := aside.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.ElementNode && child.Data == "blockquote" {
				if displayName == "" {
					displayName = username
				}
				return child, displayName
			}
		}
	}
	return nil, ""
}

func (c *cookedText) children(n *html.Node, base *url.URL) {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		c.render(child, base)
	}
}

func cookedLink(n *html.Node, base *url.URL) string {
	for _, attr := range n.Attr {
		if attr.Key != "href" || attr.Namespace != "" {
			continue
		}
		href := strings.TrimSpace(attr.Val)
		if strings.ContainsAny(href, "<>\\") {
			return ""
		}
		if base != nil && strings.HasPrefix(href, "/") {
			if ref, err := url.Parse(href); err == nil {
				href = base.ResolveReference(ref).String()
			}
		}
		if validWebURL(href) {
			return href
		}
	}
	return ""
}
