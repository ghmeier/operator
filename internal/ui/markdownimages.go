package ui

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extensionast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"golang.org/x/net/html"
)

type MarkdownImage struct {
	Start, End int
	Alt        string
	Address    string
	Width      int
	InTableRow bool
	InLink     bool
}

type MarkdownTableCell struct {
	Start, End int
}

const defaultImageAlt = "image"

var (
	markdownImagePattern = regexp.MustCompile(`!\[([^\]\n]*)\]\(\s*(<[^>\n]*>|[^\s)]*)(?:\s+(?:"[^"\n]*"|'[^'\n]*'|\([^)\n]*\)))?\s*\)`)
	imageTagPattern      = regexp.MustCompile(`(?i)<img\b[^>]*>`)
	linkTextPattern      = regexp.MustCompile(`\[((?:[^\[\]\n]|!\[[^\]\n]*\]\([^)\n]*\))*)\]\([^)\n]*\)`)
)

func MarkdownImages(body string) []MarkdownImage {
	root := parsedMarkdown(body)
	code, tables := codeRanges(root), tableCells(root)
	var found []MarkdownImage
	for _, match := range markdownImagePattern.FindAllStringSubmatchIndex(body, -1) {
		address := strings.TrimSuffix(strings.TrimPrefix(body[match[4]:match[5]], "<"), ">")
		found = append(found, MarkdownImage{Start: match[0], End: match[1], Alt: body[match[2]:match[3]], Address: address})
	}
	for _, match := range imageTagPattern.FindAllStringIndex(body, -1) {
		if image, ok := imageFromTag(body[match[0]:match[1]]); ok {
			image.Start, image.End = match[0], match[1]
			found = append(found, image)
		}
	}
	found = slices.DeleteFunc(found, func(image MarkdownImage) bool {
		return image.Address == "" || inRanges(code, image.Start)
	})
	slices.SortFunc(found, func(first, second MarkdownImage) int { return first.Start - second.Start })
	linked := linkedRanges(body)
	for index := range found {
		image := &found[index]
		lineStart := strings.LastIndexByte(body[:image.Start], '\n') + 1
		image.InTableRow = slices.ContainsFunc(tables, func(table [][]MarkdownTableCell) bool {
			return slices.ContainsFunc(table, func(row []MarkdownTableCell) bool {
				return row[0].Start >= lineStart && row[0].Start <= image.Start
			})
		})
		image.InLink = slices.ContainsFunc(linked, func(span [2]int) bool { return image.Start >= span[0] && image.End <= span[1] })
	}
	return found
}

func inRanges(spans [][2]int, position int) bool {
	return slices.ContainsFunc(spans, func(span [2]int) bool { return position >= span[0] && position < span[1] })
}

func linkedRanges(body string) [][2]int {
	var spans [][2]int
	for _, match := range linkTextPattern.FindAllStringSubmatchIndex(body, -1) {
		spans = append(spans, [2]int{match[2], match[3]})
	}
	return spans
}

func imageFromTag(tag string) (MarkdownImage, bool) {
	tokenizer := html.NewTokenizer(strings.NewReader(tag))
	if kind := tokenizer.Next(); kind != html.StartTagToken && kind != html.SelfClosingTagToken {
		return MarkdownImage{}, false
	}
	var image MarkdownImage
	for {
		key, value, more := tokenizer.TagAttr()
		switch string(key) {
		case "src":
			image.Address = strings.TrimSpace(string(value))
		case "alt":
			image.Alt = string(value)
		case "width":
			if pixels, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(string(value)), "px")); err == nil && pixels > 0 {
				image.Width = pixels
			}
		}
		if !more {
			return image, image.Address != ""
		}
	}
}

func MarkdownTables(body string) [][][]MarkdownTableCell {
	return tableCells(parsedMarkdown(body))
}

func parsedMarkdown(body string) ast.Node {
	return goldmark.New(goldmark.WithExtensions(extension.Table)).Parser().Parse(text.NewReader([]byte(body)))
}

func tableCells(root ast.Node) [][][]MarkdownTableCell {
	var tables [][][]MarkdownTableCell
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || node.Kind() != extensionast.KindTable {
			return ast.WalkContinue, nil
		}
		var rows [][]MarkdownTableCell
		for row := node.FirstChild(); row != nil; row = row.NextSibling() {
			var cells []MarkdownTableCell
			for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
				if lines := cell.Lines(); lines.Len() > 0 {
					cells = append(cells, MarkdownTableCell{Start: lines.At(0).Start, End: lines.At(0).Stop})
				}
			}
			if len(cells) > 0 {
				rows = append(rows, cells)
			}
		}
		tables = append(tables, rows)
		return ast.WalkSkipChildren, nil
	})
	return tables
}

func codeRanges(root ast.Node) [][2]int {
	var spans [][2]int
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node.Kind() {
		case ast.KindFencedCodeBlock, ast.KindCodeBlock:
			lines := node.Lines()
			if lines.Len() > 0 {
				spans = append(spans, [2]int{lines.At(0).Start, lines.At(lines.Len() - 1).Stop})
			}
		case ast.KindCodeSpan:
			if node.ChildCount() > 0 {
				first, last := node.FirstChild().(*ast.Text), node.LastChild().(*ast.Text)
				spans = append(spans, [2]int{first.Segment.Start, last.Segment.Stop})
			}
		}
		return ast.WalkContinue, nil
	})
	return spans
}

func withTextImages(body string) string {
	var rewritten strings.Builder
	consumed := 0
	for _, image := range MarkdownImages(body) {
		if !strings.HasPrefix(body[image.Start:], "<") {
			continue
		}
		replacement := textImage(image)
		if !image.InTableRow && !image.InLink {
			replacement = "\n\n" + replacement + "\n\n"
		}
		rewritten.WriteString(body[consumed:image.Start])
		rewritten.WriteString(replacement)
		consumed = image.End
	}
	rewritten.WriteString(body[consumed:])
	return rewritten.String()
}

func textImage(image MarkdownImage) string {
	alt := strings.Join(strings.Fields(strings.NewReplacer("[", " ", "]", " ").Replace(image.Alt)), " ")
	if alt == "" {
		alt = defaultImageAlt
	}
	address := image.Address
	if strings.ContainsAny(address, " ()") {
		address = "<" + address + ">"
	}
	return "![" + alt + "](" + address + ")"
}
