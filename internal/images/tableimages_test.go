package images

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/ui"
)

const (
	firstAddress  = "https://example.test/first.png"
	secondAddress = "https://example.test/second.png"
	longSentence  = "The solicitation holds different values from the signed agreement, so this sentence wraps onto further lines before reaching its lastword"
)

var (
	transmissionPattern = regexp.MustCompile(`a=t,i=(\d+),`)
	placementPattern    = regexp.MustCompile(`a=p,U=1,i=(\d+),p=(\d+),c=(\d+),r=(\d+),`)
	drawnRunPattern     = regexp.MustCompile("\x1b\\[38;2;0;0;(\\d+)m\x1b\\[58;2;0;0;(\\d+)m(" + string(ui.ImagePlaceholder) + "[^\x1b]*)\x1b\\[39m\x1b\\[59m")
)

func picturesOf(t *testing.T, width, height int) func(string) ([]byte, error) {
	t.Helper()
	encoded := encodedPicture(t, width, height)
	return func(string) ([]byte, error) { return encoded, nil }
}

func drawnCells(lines []string) map[string][]int {
	cells := map[string][]int{}
	for _, line := range lines {
		for _, match := range drawnRunPattern.FindAllStringSubmatch(line, -1) {
			selected := match[1] + "/" + match[2]
			cells[selected] = append(cells[selected], strings.Count(match[3], string(ui.ImagePlaceholder)))
		}
	}
	return cells
}

func linesDrawing(lines []string, selected string) []int {
	var indexes []int
	for index, line := range lines {
		if _, drawn := drawnCells([]string{line})[selected]; drawn {
			indexes = append(indexes, index)
		}
	}
	return indexes
}

func assertDrawnAtTransmittedSizes(t *testing.T, name string, lines []string, terminal string, images, width int) {
	t.Helper()
	if transmissions := transmissionPattern.FindAllString(terminal, -1); len(transmissions) != images {
		t.Errorf("%s: transmissions = %d, expected %d", name, len(transmissions), images)
	}
	placements := placementPattern.FindAllStringSubmatch(terminal, -1)
	if len(placements) != images {
		t.Errorf("%s: placements = %d, expected %d", name, len(placements), images)
	}
	cells := drawnCells(lines)
	for _, placement := range placements {
		selected := placement[1] + "/" + placement[2]
		columns, _ := strconv.Atoi(placement[3])
		rows, _ := strconv.Atoi(placement[4])
		if !slices.Equal(cells[selected], slices.Repeat([]int{columns}, rows)) {
			t.Errorf("%s: placement %s is drawn as %v, expected %d rows of %d", name, selected, cells[selected], rows, columns)
		}
	}
	for _, line := range lines {
		plain := ansi.Strip(line)
		if ansi.StringWidth(line) > width {
			t.Errorf("%s: a line is %d wide: %q", name, ansi.StringWidth(line), plain)
		}
		if strings.ContainsAny(plain, rowMarker+"\ue000\ue001\ue002\ue003") {
			t.Errorf("%s: a layout character remains: %q", name, plain)
		}
	}
}

func TestRenderDrawsTheImagesOfATableAtEveryTerminalWidth(t *testing.T) {
	body := "| | |\n|---|---|\n| " + longSentence + " | ![](" + firstAddress + ") |\n| Details | ![](" + secondAddress + ") |\n"
	for _, width := range []int{100, 140, 180} {
		gallery, terminal, _ := enabledGallery(t)
		loaded(t, gallery, []string{body}, picturesOf(t, 1600, 900))

		lines := gallery.Render(body, width)

		assertDrawnAtTransmittedSizes(t, strconv.Itoa(width), lines, terminal.String(), 2, width)
	}
}

func TestRenderDrawsEveryImageOfATableWhole(t *testing.T) {
	first, second := "![one]("+firstAddress+")", "![two]("+secondAddress+")"
	for name, body := range map[string]string{
		"two in one cell":       "| a | b |\n|-|-|\n| " + first + " " + second + " | x |\n",
		"beside text in a cell": "| a |\n|-|\n| _before_ " + first + " after |\n| " + second + " |\n",
		"in the header":         "| " + first + " | " + second + " |\n|-|-|\n| x | y |\n",
		"two in a header cell":  "| " + first + " " + second + " | b |\n|-|-|\n| x | y |\n",
		"in following tables":   "| a |\n|-|\n| " + first + " |\n\n| b |\n|-|\n| " + second + " |\n",
		"on a list marker line": "- | a | b |\n  |---|---|\n  | " + first + " | " + second + " |\n",
		"without leading pipes": "a | b\n---|---\n" + first + " | x\ny | " + second + "\n",
		"an empty first cell":   "| a | b |\n|-|-|\n|| " + first + " |\n| | " + second + " |\n",
		"an escaped pipe":       "| a\\|b | c |\n|-|-|\n| x\\|y " + first + " | " + second + " |\n",
		"an image tag":          "| a | b |\r\n|-|-|\r\n| <img src=\"" + firstAddress + "\"> | " + second + " |\r\n",
	} {
		gallery, terminal, _ := enabledGallery(t)
		loaded(t, gallery, []string{body}, picturesOf(t, 1600, 900))

		lines := gallery.Render(body, 100)

		assertDrawnAtTransmittedSizes(t, name, lines, terminal.String(), 2, 100)
		if plain := ansi.Strip(strings.Join(lines, "\n")); strings.Contains(plain, "|-") || strings.Contains(plain, "| ") {
			t.Errorf("%s: the table was left as source:\n%s", name, plain)
		}
	}
}

func TestRenderDrawsImagesSideBySideInATableRow(t *testing.T) {
	body := "| Before | After |\n|---|---|\n| ![](" + firstAddress + ") | ![](" + secondAddress + ") |\n"
	gallery, _, _ := enabledGallery(t)
	loaded(t, gallery, []string{body}, picturesOf(t, 300, 200))

	lines := gallery.Render(body, 100)

	first, second := linesDrawing(lines, "1/1"), linesDrawing(lines, "2/1")
	if len(first) == 0 || !slices.Equal(first, second) {
		t.Fatalf("first image on lines %v, second on %v", first, second)
	}
}

func TestRenderLeavesOneEmptyLineBelowATableRowWithAnImage(t *testing.T) {
	body := "| a | b |\n|---|---|\n| " + longSentence + " | ![](" + firstAddress + ") |\n| Details | ![](" + secondAddress + ") |\n"
	gallery, _, _ := enabledGallery(t)
	loaded(t, gallery, []string{body}, picturesOf(t, 300, 200))

	lines := gallery.Render(body, 100)

	first, second := linesDrawing(lines, "1/1"), linesDrawing(lines, "2/1")
	if len(first) == 0 || len(second) == 0 || second[0] != first[len(first)-1]+2 {
		t.Fatalf("first image on lines %v, second on %v", first, second)
	}
}

func TestRenderStartsTheTextsOfAFirstColumnAtTheSameColumn(t *testing.T) {
	body := "| Heading | b |\n|---|---|\n| " + longSentence + " | ![](" + firstAddress + ") |\n| Details | ![](" + secondAddress + ") |\n"
	gallery, _, _ := enabledGallery(t)
	loaded(t, gallery, []string{body}, picturesOf(t, 300, 200))

	lines := gallery.Render(body, 100)

	starts := map[string]int{}
	for _, line := range lines {
		plain := ansi.Strip(line)
		for _, text := range []string{"Heading", "The solicitation", "Details"} {
			if before, _, found := strings.Cut(plain, text); found {
				starts[text] = ansi.StringWidth(before)
			}
		}
	}
	if len(starts) != 3 || starts["The solicitation"] != starts["Heading"] || starts["Details"] != starts["Heading"] {
		t.Fatalf("starts = %v in %q", starts, lines)
	}
}

func TestRenderKeepsTheQuoteBarBesideEveryLineOfAQuotedTable(t *testing.T) {
	body := "> | a | b |\n> |---|---|\n> | " + longSentence + " | ![](" + firstAddress + ") |\n>\n> afterwards\n"
	gallery, terminal, _ := enabledGallery(t)
	loaded(t, gallery, []string{body}, picturesOf(t, 400, 400))

	lines := gallery.Render(body, 100)

	assertDrawnAtTransmittedSizes(t, "quoted", lines, terminal.String(), 1, 100)
	for _, index := range linesDrawing(lines, "1/1") {
		if plain := ansi.Strip(lines[index]); !strings.HasPrefix(strings.TrimLeft(plain, " "), quoteBar) || strings.Count(plain, quoteBar) != 2 {
			t.Fatalf("line %d lacks the quote bar or the column separator: %q", index, plain)
		}
	}
}

func TestRenderContinuesWrappedTextBesideATableImage(t *testing.T) {
	body := "| a | b |\n|---|---|\n| " + longSentence + " | ![](" + firstAddress + ") |\n"
	gallery, _, _ := enabledGallery(t)
	loaded(t, gallery, []string{body}, picturesOf(t, 400, 400))

	lines := gallery.Render(body, 100)

	last := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(ansi.Strip(line), "lastword") })
	if !slices.Contains(linesDrawing(lines, "1/1"), last) {
		t.Fatalf("the text ends on line %d, the image is on %v", last, linesDrawing(lines, "1/1"))
	}
}

func TestRenderKeepsTheAltTextOfAFailedImageBesideADrawnOne(t *testing.T) {
	body := "| a | b |\n|---|---|\n| ![broken](" + firstAddress + ") | ![](" + secondAddress + ") |\n"
	gallery, terminal, _ := enabledGallery(t)
	picture := encodedPicture(t, 300, 200)
	loaded(t, gallery, []string{body}, func(address string) ([]byte, error) {
		if address == firstAddress {
			return nil, errors.New("not found")
		}
		return picture, nil
	})

	lines := gallery.Render(body, 100)

	assertDrawnAtTransmittedSizes(t, "one failed", lines, terminal.String(), 1, 100)
	if !strings.Contains(ansi.Strip(strings.Join(lines, "\n")), "broken") {
		t.Fatalf("lines = %q", lines)
	}
}
