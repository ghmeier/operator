package ui

import (
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/ast"
	"golang.org/x/net/html"
)

const (
	paragraphMargin     = 2
	detailsIndentation  = "  "
	detailsMarker       = "▾ "
	defaultSummary      = "Details"
	detailsElement      = "details"
	summaryElement      = "summary"
	headingInPlaceOfTag = "# "
)

var detailsTagPattern = regexp.MustCompile(`(?i)<(/?)(details|summary)(?:\s(?:"[^"]*"|'[^']*'|[^"'<>])*)?/?>`)

type detailsTag struct {
	start, end   int
	element      string
	closing      bool
	opensAtLevel bool
}

type detailsBlock struct {
	start, end int
	summary    string
	content    string
}

func RenderWithDetails(body string, width int, render func(body string, width int) []string) []string {
	contentWidth := width - len(detailsIndentation)
	var blocks []detailsBlock
	if contentWidth >= narrowestMarkdownWrap+markdownWrapInset {
		blocks = detailsBlocks(body)
	}
	if len(blocks) == 0 {
		return render(body, width)
	}
	var lines []string
	add := func(section []string) {
		if len(section) == 0 {
			return
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, section...)
	}
	consumed := 0
	for _, block := range blocks {
		add(withoutBlankEdges(render(strings.TrimLeft(body[consumed:block.start], " \t"), width)))
		section := detailsTitle(block.summary, width)
		for _, line := range withoutBlankEdges(RenderWithDetails(block.content, contentWidth, render)) {
			section = append(section, detailsIndentation+line)
		}
		add(section)
		consumed = block.end
	}
	add(withoutBlankEdges(render(strings.TrimLeft(body[consumed:], " \t"), width)))
	return lines
}

func withoutBlankEdges(lines []string) []string {
	isVisible := func(line string) bool { return strings.TrimSpace(ansi.Strip(line)) != "" }
	first := slices.IndexFunc(lines, isVisible)
	if first < 0 {
		return nil
	}
	last := len(lines) - 1
	for !isVisible(lines[last]) {
		last--
	}
	return lines[first : last+1]
}

func detailsTitle(summary string, width int) []string {
	markerWidth := ansi.StringWidth(detailsMarker)
	wrapped := ansi.Wrap(summary, max(width-2*paragraphMargin-markerWidth, 1), "")
	var lines []string
	for index, text := range strings.Split(wrapped, "\n") {
		lead := detailsMarker
		if index > 0 {
			lead = strings.Repeat(" ", markerWidth)
		}
		lines = append(lines, strings.Repeat(" ", paragraphMargin)+BoldStyle.Render(lead+text))
	}
	return lines
}

func detailsBlocks(body string) []detailsBlock {
	tags := detailsTags(body)
	var blocks []detailsBlock
	consumed := 0
	for index, tag := range tags {
		if tag.element != detailsElement || !tag.opensAtLevel || tag.start < consumed {
			continue
		}
		closer, closed := closingDetails(tags[index+1:])
		if !closed {
			continue
		}
		block := detailsBlock{start: tag.start, end: closer.end, summary: defaultSummary}
		contentStart := tag.end
		if summary, end, found := leadingSummary(body, tag.end, tags[index+1:]); found {
			contentStart = end
			if summary != "" {
				block.summary = summary
			}
		}
		block.content = strings.TrimLeft(body[contentStart:closer.start], " \t")
		blocks = append(blocks, block)
		consumed = block.end
	}
	return blocks
}

func closingDetails(following []detailsTag) (detailsTag, bool) {
	depth := 0
	for _, tag := range following {
		switch {
		case tag.element != detailsElement:
		case !tag.closing:
			depth++
		case depth > 0:
			depth--
		default:
			return tag, true
		}
	}
	return detailsTag{}, false
}

func leadingSummary(body string, from int, following []detailsTag) (summary string, end int, found bool) {
	if len(following) == 0 {
		return "", 0, false
	}
	opening := following[0]
	if opening.element != summaryElement || opening.closing || strings.TrimSpace(body[from:opening.start]) != "" {
		return "", 0, false
	}
	for _, tag := range following[1:] {
		if tag.element == detailsElement {
			break
		}
		if tag.closing {
			return summaryText(body[opening.end:tag.start]), tag.end, true
		}
	}
	return "", 0, false
}

func summaryText(markup string) string {
	tokenizer := html.NewTokenizer(strings.NewReader(markup))
	var text strings.Builder
	for kind := tokenizer.Next(); kind != html.ErrorToken; kind = tokenizer.Next() {
		if kind == html.TextToken {
			text.Write(tokenizer.Text())
		}
	}
	return Printable(strings.Join(strings.Fields(text.String()), " "))
}

func detailsTags(body string) []detailsTag {
	matches := detailsTagPattern.FindAllStringSubmatchIndex(body, -1)
	if len(matches) == 0 {
		return nil
	}
	// goldmark reads from a tag's line to the next blank line as raw HTML, hiding any code there. A heading interrupts
	// the same blocks a details tag does and ends with its line.
	masked := []byte(body)
	for _, match := range matches {
		lineStart := strings.LastIndexByte(body[:match[0]], '\n') + 1
		if indentation := body[lineStart:match[0]]; len(indentation) <= 3 && strings.Trim(indentation, " ") == "" {
			copy(masked[match[0]:], headingInPlaceOfTag)
		}
	}
	root := parsedMarkdown(string(masked))
	topLevelHeadings := map[int]bool{}
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		if node.Kind() == ast.KindHeading && node.Lines().Len() > 0 {
			topLevelHeadings[node.Lines().At(0).Start] = true
		}
	}
	code := codeRanges(root)
	var tags []detailsTag
	for _, match := range matches {
		if inRanges(code, match[0]) {
			continue
		}
		tags = append(tags, detailsTag{
			start:        match[0],
			end:          match[1],
			element:      strings.ToLower(body[match[4]:match[5]]),
			closing:      match[3] > match[2],
			opensAtLevel: topLevelHeadings[match[0]+len(headingInPlaceOfTag)],
		})
	}
	return tags
}
