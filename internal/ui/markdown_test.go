package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestRenderMarkdownGivesNoLinesForABlankBody(t *testing.T) {
	if lines := RenderMarkdown("  \n", 80); len(lines) != 0 {
		t.Fatalf("lines = %q", lines)
	}
}

func TestRenderMarkdownRendersTheBodyText(t *testing.T) {
	rendered := ansi.Strip(strings.Join(RenderMarkdown("# Heading\n\nSome words", 80), "\n"))

	if !strings.Contains(rendered, "Heading") || !strings.Contains(rendered, "Some words") {
		t.Fatalf("rendered = %q", rendered)
	}
}

func TestRenderMarkdownKeepsTheBodyFromSendingControlSequences(t *testing.T) {
	for name, body := range map[string]string{
		"written out":                "plain \x1b]0;owned\a",
		"eight-bit":                  "plain \u009d0;owned\u009c",
		"as references":              "plain &#x1b;]0;owned&#7;",
		"as a reference in code":     "plain `&#27;]0;owned`",
		"as a reference in a tag":    "<img alt=\"&#27;]0;owned&#7;\" src=\"a.png\">",
		"as references in a summary": "<details><summary>&#27;]0;owned&#7;</summary></details>",
	} {
		rendered := strings.Join(RenderMarkdown(body, 80), "\n")

		if strings.Contains(rendered, "\x1b]") || strings.ContainsAny(rendered, "\a\u009c\u009d") {
			t.Errorf("%s: rendered = %q", name, rendered)
		}
	}
}

func TestRenderMarkdownShowsTheAltTextAndAddressOfAnImageTag(t *testing.T) {
	const address = "https://github.com/user-attachments/assets/0b0d1f3c"
	for name, body := range map[string]string{
		"alone":             "Before\n\n<img width=\"300\" alt=\"the dialog\" src=\"" + address + "\">\n",
		"in a block":        "<p align=\"center\"><img alt=\"the dialog\" src=\"" + address + "\"></p>\n",
		"in a table":        "| a | b |\n| - | - |\n| <img alt=\"the dialog\" src=\"" + address + "\"> | x |\n",
		"without alt":       "<img src=\"" + address + "\">",
		"in a link":         "[<img alt=\"the dialog\" src=\"" + address + "\">](https://example.test/open)\n",
		"an image link":     "[![the dialog](" + address + ")](https://example.test/open)\n",
		"in a block anchor": "<p align=\"center\"><a href=\"https://example.test/open\"><img alt=\"the dialog\" src=\"" + address + "\"></a></p>\n",
		"in an anchor":      "Open: <a href=\"https://example.test/open\"><img alt=\"the dialog\" src=\"" + address + "\"></a>\n",
		"self-closing":      "<IMG SRC=\"" + address + "\" alt=\"the dialog\" />",
	} {
		rendered := ansi.Strip(strings.Join(RenderMarkdown(body, 120), "\n"))

		if !strings.Contains(rendered, address) {
			t.Errorf("%s: the address is missing:\n%s", name, rendered)
		}
		if strings.Contains(rendered, "![") {
			t.Errorf("%s: the image was left as unrendered markdown:\n%s", name, rendered)
		}
		expectedAlt := "the dialog"
		if name == "without alt" {
			expectedAlt = "image"
		}
		if !strings.Contains(rendered, expectedAlt) {
			t.Errorf("%s: the alt text %q is missing:\n%s", name, expectedAlt, rendered)
		}
	}
}

func TestRenderMarkdownLeavesAnImageTagInsideCodeAsWritten(t *testing.T) {
	const tag = `<img src="figure.png" alt="figure">`
	for name, body := range map[string]string{
		"fenced":   "```html\n" + tag + "\n```\n",
		"indented": "Text\n\n    " + tag + "\n",
		"span":     "Use `" + tag + "` for pictures.\n",
	} {
		rendered := ansi.Strip(strings.Join(RenderMarkdown(body, 120), "\n"))

		if !strings.Contains(rendered, tag) {
			t.Errorf("%s: the tag was rewritten:\n%s", name, rendered)
		}
	}
}

func TestMarkdownImagesReportsTableRowsAndTheWidthAttribute(t *testing.T) {
	body := "![plain](a.png \"title\")\n\n  | <img src=\"b.png\" width=\"250px\" alt=\"wide\"> |\n  |---|\n"

	images := MarkdownImages(body)

	if len(images) != 2 {
		t.Fatalf("images = %+v", images)
	}
	if images[0].Address != "a.png" || images[0].Alt != "plain" || images[0].InTableRow {
		t.Fatalf("first image = %+v", images[0])
	}
	if images[1].Address != "b.png" || images[1].Width != 250 || !images[1].InTableRow {
		t.Fatalf("second image = %+v", images[1])
	}
}

func TestRenderMarkdownKeepsAnImageInsideALinkInlineAndTheLinkReadable(t *testing.T) {
	const (
		image = "https://example.test/badge.svg"
		link  = "https://example.test/open"
	)
	for name, body := range map[string]string{
		"tag in a link":   "[<img alt=\"Open in X\" src=\"" + image + "\">](" + link + ")",
		"image in a link": "[![Open in X](" + image + ")](" + link + ")",
	} {
		rendered := RenderMarkdown(body, 200)

		plain := ansi.Strip(strings.Join(rendered, "\n"))
		if len(rendered) != 1 || !strings.Contains(plain, "Open in X") || !strings.Contains(plain, image) {
			t.Errorf("%s: rendered = %q", name, rendered)
		}
		if !strings.Contains(plain, link) {
			t.Errorf("%s: the link address is missing: %q", name, plain)
		}
	}
}

func TestMarkdownImagesTellsImagesInLinksFromImagesInTableRows(t *testing.T) {
	body := "![free](a.png)\n\n[![linked](b.png)](u)\n\n[<img src=\"c.png\">](u)\n\n<a href=\"u\"><img src=\"d.png\"></a>\n\n| ![cell](e.png) |\n|---|\n\n| ![no table](f.png) |\n\nx | y\n---|---\nz | ![bare](g.png)\n\n- | ![listed](h.png) |\n  |---|\n"

	var inLinks, inTableRows []string
	for _, image := range MarkdownImages(body) {
		if image.InLink {
			inLinks = append(inLinks, image.Address)
		}
		if image.InTableRow {
			inTableRows = append(inTableRows, image.Address)
		}
	}

	if strings.Join(inLinks, " ") != "b.png c.png" {
		t.Fatalf("images in links = %v", inLinks)
	}
	if strings.Join(inTableRows, " ") != "e.png g.png h.png" {
		t.Fatalf("images in table rows = %v", inTableRows)
	}
}

func TestRenderMarkdownExpandsTabsSoMeasuredWidthMatchesTheTerminal(t *testing.T) {
	lines := RenderMarkdown("```\nfunc x() {\n\treturn\n}\n```\r\n", 40)

	for _, line := range lines {
		if strings.ContainsAny(line, "\t\r") {
			t.Fatalf("line %q holds a character the terminal would not measure as the host does", line)
		}
	}
}
