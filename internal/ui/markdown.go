package ui

import (
	"bytes"
	"strconv"
	"strings"
	"sync"

	glamour "charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	table "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var (
	markdownParser = goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.DefinitionList),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	).Parser()
	markdownRenderers sync.Map
)

type markdownRenderer struct {
	mu sync.Mutex
	renderer.Renderer
}

func renderMarkdown(source []byte, doc ast.Node, width int, compact bool) (string, error) {
	key := struct {
		width   int
		compact bool
	}{width, compact}
	cached, ok := markdownRenderers.Load(key)
	if !ok {
		style := styles.NoTTYStyleConfig
		style.Emph = glamour.StylePrimitive{Italic: new(true)}
		style.Strong = glamour.StylePrimitive{Bold: new(true)}
		style.Code.StylePrimitive = glamour.StylePrimitive{Inverse: new(true)}
		style.Heading.Bold = new(true)
		style.H1.Prefix = "◆ "
		style.H2.Prefix = "▌ "
		style.H3.Prefix = "▎ "
		style.H4.Prefix = "▏ "
		style.H5.Prefix = "• "
		style.H6.Prefix = "· "
		style.Strikethrough = glamour.StylePrimitive{CrossedOut: new(true)}
		style.BlockQuote.IndentToken = new("│ ")
		style.Task.Unticked = "☐ "
		style.Task.Ticked = "☑ "
		style.Table.RowSeparator = new("─")
		style.Table.ColumnSeparator = new("│")
		style.Table.CenterSeparator = new("┼")
		if compact {
			style.Document.Margin = nil
		}
		ansiRenderer := glamour.NewRenderer(glamour.Options{
			Styles: style, WordWrap: width, PreserveNewLines: true, InlineTableLinks: true,
		})
		cached, _ = markdownRenderers.LoadOrStore(key, &markdownRenderer{Renderer: renderer.NewRenderer(
			renderer.WithNodeRenderers(util.Prioritized(ansiRenderer, 1000)),
		)})
	}
	r := cached.(*markdownRenderer)
	var output bytes.Buffer
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.Render(&output, source, doc)
	return strings.Trim(output.String(), "\n"), err
}

func wrapLines(value string, width int, links bool) []string {
	return markdownLines(value, width, links, nil)
}

func markdownLines(value string, width int, links bool, style *Style) []string {
	if width <= 0 {
		return []string{""}
	}
	// Terminal styling and hyperlinks come from the renderer, never the source.
	value = stripANSI(value)
	if style != nil {
		value = normalizeDiscourseQuotes(value)
	}
	source := []byte(expandBareWebURLs(value))
	doc := markdownParser.Parse(text.NewReader(source))
	lines, err := renderMarkdownDocument(source, doc, width, links, style, false)
	if err != nil {
		return webTextLines(linkify(stripHTML(value), links), width, links)
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

func renderMarkdownDocument(source []byte, doc ast.Node, width int, links bool, style *Style, inQuote bool) ([]string, error) {
	// Parse the whole document so references resolve across table boundaries.
	// Render consecutive prose blocks together to keep Glamour's spacing.
	var lines []string
	add := func(section []string) {
		if len(section) == 0 {
			return
		}
		if len(lines) != 0 {
			lines = append(lines, "")
		}
		lines = append(lines, section...)
	}
	prose := ast.NewDocument()
	flush := func() error {
		if !prose.HasChildren() {
			return nil
		}
		section, err := renderMarkdown(source, prose, width, inQuote)
		add(webTextLines(section, width, links))
		prose.RemoveChildren(prose)
		return err
	}
	for block := doc.FirstChild(); block != nil; block = doc.FirstChild() {
		doc.RemoveChild(doc, block)
		switch node := block.(type) {
		case *table.Table:
			if err := flush(); err != nil {
				return nil, err
			}
			section, err := renderMarkdownTable(source, node, width)
			if err != nil {
				return nil, err
			}
			add(webTextLines(section, width, links))
			continue
		case *ast.Blockquote:
			if style != nil && width >= 5 {
				if err := flush(); err != nil {
					return nil, err
				}
				section, err := renderMarkdownDocument(source, node, width-3, links, style, true)
				if err != nil {
					return nil, err
				}
				border := style.Text("┃", roleSeparator)
				for i, line := range section {
					body := style.Text(" "+padLine(line, width-2), roleListText)
					section[i] = withDefaultBackground(border+body, style.input.GetBackground())
				}
				add(section)
				continue
			}
		}
		prose.AppendChild(prose, block)
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return lines, nil
}

func renderMarkdownTable(source []byte, grid *table.Table, width int) (string, error) {
	sizes := make([]int, len(grid.Alignments))
	rows := make([][]string, 0, grid.ChildCount())
	for row := grid.FirstChild(); row != nil; row = row.NextSibling() {
		cells := make([]string, len(sizes))
		for cell, col := row.FirstChild(), 0; cell != nil; cell, col = cell.NextSibling(), col+1 {
			doc, paragraph := ast.NewDocument(), ast.NewParagraph()
			doc.AppendChild(doc, paragraph)
			var inline ast.Node = paragraph
			if row.Kind() == table.KindTableHeader {
				inline = ast.NewEmphasis(2)
				paragraph.AppendChild(paragraph, inline)
			}
			for child := cell.FirstChild(); child != nil; child = cell.FirstChild() {
				cell.RemoveChild(cell, child)
				inline.AppendChild(inline, child)
			}
			value, err := renderMarkdown(source, doc, 0, true)
			if err != nil {
				return "", err
			}
			cells[col] = value
			sizes[col] = max(sizes[col], visibleWidth(value))
		}
		rows = append(rows, cells)
	}

	total := 2 * max(len(sizes)-1, 0)
	for _, size := range sizes {
		total += size
	}
	var lines []string
	if total <= width {
		for i, cells := range rows {
			for col, value := range cells {
				pad := sizes[col] - visibleWidth(value)
				var left int
				switch grid.Alignments[col] {
				case table.AlignCenter:
					left = pad / 2
				case table.AlignRight:
					left = pad
				}
				cells[col] = strings.Repeat(" ", left) + value + strings.Repeat(" ", pad-left)
			}
			lines = append(lines, strings.TrimRight(strings.Join(cells, "  "), " "))
			if i == 0 {
				lines = append(lines, strings.Repeat("─", total))
			}
		}
	} else if len(rows) == 1 {
		lines = rows[0]
	} else if len(rows) > 1 {
		for _, cells := range rows[1:] {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			for col, value := range cells {
				label := rows[0][col]
				if label == "" {
					label = "#" + strconv.Itoa(col+1)
				}
				lines = append(lines, label+": "+value)
			}
		}
	}
	return strings.Join(lines, "\n"), nil
}
