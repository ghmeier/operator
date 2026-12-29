package images

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extensionast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"github.com/ghmeier/operator/internal/ui"
)

const (
	rowMarker         = "\u034f"
	firstRunCharacter = '\ue000'
	ruleSegment       = '─'
	ruleCrossing      = '┼'
)

type tableImage struct {
	source    ui.MarkdownImage
	picture   entry
	cellStart int
	character rune
	columns   int
	rows      int
}

func (image *tableImage) limitColumns(limit int) {
	image.columns, image.rows = cellSize(image.picture.width, image.picture.height, image.source.Width, limit+horizontalMargin)
}

type tableImages struct {
	rowStarts []int
	images    []*tableImage
}

func (gallery *Gallery) tableImages(body string, images []ui.MarkdownImage, width int) tableImages {
	var found tableImages
	loaded := map[int]*tableImage{}
	for _, image := range images {
		if !image.InTableRow || image.InLink {
			continue
		}
		if picture, isLoaded := gallery.picture(image.Address); isLoaded {
			columns, rows := cellSize(picture.width, picture.height, image.Width, width)
			loaded[image.Start] = &tableImage{source: image, picture: picture, columns: columns, rows: rows}
		}
	}
	if len(loaded) == 0 {
		return found
	}
	character := firstRunCharacter
	for _, table := range tableCells(body) {
		var inTable []*tableImage
		for _, row := range table {
			for _, cell := range row {
				for _, image := range images {
					drawn, isLoaded := loaded[image.Start]
					if !isLoaded || image.Start < cell.Start || image.End > cell.Stop {
						continue
					}
					for strings.ContainsRune(body, character) {
						character++
					}
					drawn.character, drawn.cellStart = character, cell.Start
					character++
					inTable = append(inTable, drawn)
				}
			}
		}
		if len(inTable) == 0 {
			continue
		}
		found.images = append(found.images, inTable...)
		for _, row := range table {
			found.rowStarts = append(found.rowStarts, strings.LastIndexByte(body[:row[0].Start], '\n')+1)
		}
	}
	return found
}

func tableCells(body string) [][][]text.Segment {
	root := goldmark.New(goldmark.WithExtensions(extension.Table)).Parser().Parse(text.NewReader([]byte(body)))
	var tables [][][]text.Segment
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || node.Kind() != extensionast.KindTable {
			return ast.WalkContinue, nil
		}
		var rows [][]text.Segment
		for row := node.FirstChild(); row != nil; row = row.NextSibling() {
			var cells []text.Segment
			for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
				if lines := cell.Lines(); lines.Len() > 0 {
					cells = append(cells, lines.At(0))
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

func (tables tableImages) replacements(body string) []replacement {
	var changes []replacement
	startsImage := map[int]bool{}
	for _, image := range tables.images {
		startsImage[image.source.Start] = true
		changes = append(changes, replacement{start: image.source.Start, end: image.source.End, text: strings.Repeat(string(image.character), image.columns)})
	}
	for _, lineStart := range tables.rowStarts {
		start := afterSpaces(body, lineStart)
		if strings.HasPrefix(body[start:], "|") {
			start++
		}
		content := afterSpaces(body, start)
		// A space after the marker would let an image wrap away from it, yet without one "_italic_" does not open.
		marker := rowMarker + " "
		if startsImage[content] {
			marker = rowMarker
		}
		changes = append(changes, replacement{start: start, end: content, text: marker})
	}
	return changes
}

func afterSpaces(body string, position int) int {
	return len(body) - len(strings.TrimLeft(body[position:], " \t"))
}

func (tables *tableImages) narrowToColumns(rendered []string) bool {
	longest := longestRuns(rendered)
	cellsWithALostImage := map[int]bool{}
	for _, image := range tables.images {
		if longest[image.character] == 0 {
			cellsWithALostImage[image.cellStart] = true
		}
	}
	narrowed := false
	tables.images = slices.DeleteFunc(tables.images, func(image *tableImage) bool {
		limit := image.columns
		if run := longest[image.character]; run > 0 {
			limit = min(limit, run)
		}
		// A table header is cut off rather than wrapped, which can leave nothing of an image to measure.
		if cellsWithALostImage[image.cellStart] {
			limit = min(limit, image.columns/2)
		}
		if limit == image.columns {
			return false
		}
		narrowed = true
		if limit == 0 {
			return true
		}
		image.limitColumns(limit)
		return false
	})
	return narrowed
}

func longestRuns(lines []string) map[rune]int {
	longest := map[rune]int{}
	for _, line := range lines {
		var previous rune
		length := 0
		for _, character := range ansi.Strip(line) {
			if character != previous {
				previous, length = character, 0
			}
			length++
			longest[character] = max(longest[character], length)
		}
	}
	return longest
}

func (gallery *Gallery) drawTableImages(tables tableImages, lines []string) []string {
	if len(tables.rowStarts) == 0 {
		return lines
	}
	placed := placedImages{}
	for _, image := range tables.images {
		placed[image.character] = gallery.placeholderRows(image.source.Address, image.picture.path, image.columns, image.rows)
	}
	var drawn []string
	var separators []int
	for start := 0; start < len(lines); {
		if !isMarked(lines[start]) {
			drawn = append(drawn, lines[start])
			start++
			continue
		}
		end := start + 1
		isHeader := end < len(lines) && isRule(lines[end])
		if isHeader {
			separators = crossings(lines[end])
		} else {
			for end < len(lines) && !isMarked(lines[end]) && strings.TrimSpace(ansi.Strip(lines[end])) != "" {
				end++
			}
		}
		row, hasImage := placed.row(lines[start:end], separators)
		drawn = append(drawn, row...)
		if hasImage && end < len(lines) && (isHeader || isMarked(lines[end])) {
			drawn = append(drawn, blankRow(lines[start], separators))
		}
		start = end
	}
	return drawn
}

func isMarked(line string) bool {
	return strings.Contains(line, rowMarker)
}

func isRule(line string) bool {
	plain := strings.TrimSpace(ansi.Strip(line))
	return plain != "" && strings.Trim(plain, string([]rune{ruleSegment, ruleCrossing})) == ""
}

func crossings(rule string) []int {
	plain := ansi.Strip(rule)
	var columns []int
	for index, character := range plain {
		if character == ruleCrossing {
			columns = append(columns, ansi.StringWidth(plain[:index]))
		}
	}
	return columns
}

type span struct{ left, right int }

func cellSpans(line string, separators []int) []span {
	var spans []span
	left := 0
	for _, separator := range separators {
		spans = append(spans, span{left, separator})
		left = separator + 1
	}
	return append(spans, span{left, ansi.StringWidth(line)})
}

func joinCells(line string, spans []span, cells []string) string {
	var joined strings.Builder
	for index, cell := range cells {
		if index > 0 {
			joined.WriteString(ansi.Cut(line, spans[index].left-1, spans[index].left))
		}
		joined.WriteString(cell)
		joined.WriteString(strings.Repeat(" ", max(0, spans[index].right-spans[index].left-ansi.StringWidth(cell))))
	}
	return joined.String()
}

func blankRow(line string, separators []int) string {
	spans := cellSpans(line, separators)
	return joinCells(line, spans, make([]string, len(spans)))
}

type placedImages map[rune][]string

func (placed placedImages) row(lines []string, separators []int) (drawn []string, hasImage bool) {
	spans := cellSpans(lines[0], separators)
	cells := make([][]string, len(spans))
	height := 1
	for column, bounds := range spans {
		for index, line := range lines {
			cell := ansi.Cut(line, bounds.left, bounds.right)
			if index == 0 && column == 0 {
				cell = withoutRowMarker(cell)
			}
			if strings.IndexFunc(cell, placed.covers) >= 0 {
				hasImage = true
			}
			cells[column] = append(cells[column], placed.expand(cell)...)
		}
		for len(cells[column]) > 0 && strings.TrimSpace(ansi.Strip(cells[column][len(cells[column])-1])) == "" {
			cells[column] = cells[column][:len(cells[column])-1]
		}
		height = max(height, len(cells[column]))
	}
	for index := range height {
		row := make([]string, len(spans))
		for column := range spans {
			if index < len(cells[column]) {
				row[column] = cells[column][index]
			}
		}
		drawn = append(drawn, joinCells(lines[0], spans, row))
	}
	return drawn, hasImage
}

func withoutRowMarker(cell string) string {
	before, after, _ := strings.Cut(cell, rowMarker)
	if strings.HasPrefix(ansi.Strip(after), " ") {
		after = strings.Replace(after, " ", "", 1)
	}
	return before + after
}

func (placed placedImages) covers(character rune) bool {
	_, isImage := placed[character]
	return isImage
}

func (placed placedImages) expand(line string) []string {
	height := 1
	for _, character := range line {
		height = max(height, len(placed[character]))
	}
	expanded := make([]strings.Builder, height)
	writeText := func(text string) {
		expanded[0].WriteString(text)
		for index := 1; index < height; index++ {
			expanded[index].WriteString(strings.Repeat(" ", ansi.StringWidth(text)))
		}
	}
	for {
		start := strings.IndexFunc(line, placed.covers)
		if start < 0 {
			break
		}
		character, size := utf8.DecodeRuneInString(line[start:])
		rest := strings.TrimLeft(line[start:], string(character))
		columns := (len(line) - start - len(rest)) / size
		writeText(line[:start])
		for index := range expanded {
			if rows := placed[character]; index < len(rows) {
				expanded[index].WriteString(rows[index])
			} else {
				expanded[index].WriteString(strings.Repeat(" ", columns))
			}
		}
		line = rest
	}
	writeText(line)
	lines := make([]string, height)
	for index := range expanded {
		lines[index] = expanded[index].String()
	}
	return lines
}
