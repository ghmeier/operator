package ui

import (
	"html"
	"regexp"
	"strings"

	"github.com/charmbracelet/glamour"
)

const (
	narrowestMarkdownWrap = 20
	markdownMargin        = 2
	markdownWrapInset     = 2 * markdownMargin
)

var numericCharacterReference = regexp.MustCompile(`&#(?:[xX][0-9a-fA-F]+|[0-9]+);?`)

// glamour decodes character references after parsing, so "&#27;" would reach the terminal as an escape.
func withoutControlReferences(body string) string {
	return numericCharacterReference.ReplaceAllStringFunc(body, func(reference string) string {
		if decoded := html.UnescapeString(reference); Printable(decoded) != decoded {
			return "\uFFFD"
		}
		return reference
	})
}

func RenderMarkdown(body string, width int) []string {
	return RenderWithDetails(body, width, renderMarkdownText)
}

func renderMarkdownText(body string, width int) []string {
	body = withTextImages(withoutControlReferences(Printable(body)))
	if strings.TrimSpace(body) == "" {
		return nil
	}
	theme := "light"
	if DarkBackground {
		theme = "dark"
	}
	renderer, err := glamour.NewTermRenderer(glamour.WithStandardStyle(theme), glamour.WithWordWrap(max(width-markdownWrapInset, narrowestMarkdownWrap)))
	if err == nil {
		if rendered, err := renderer.Render(body); err == nil {
			return strings.Split(strings.Trim(rendered, "\n"), "\n")
		}
	}
	return strings.Split(body, "\n")
}
