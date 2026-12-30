package images

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/ui"
)

const pictureAddress = "https://github.com/user-attachments/assets/0b0d1f3c"

func encodedPicture(t *testing.T, width, height int) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

func enabledGallery(t *testing.T) (*Gallery, *strings.Builder, string) {
	t.Helper()
	var terminal strings.Builder
	directory := t.TempDir()
	gallery := New()
	if err := gallery.Enable(&terminal, directory); err != nil {
		t.Fatal(err)
	}
	return gallery, &terminal, directory
}

func loaded(t *testing.T, gallery *Gallery, bodies []string, fetch func(string) ([]byte, error)) {
	t.Helper()
	command := gallery.Load(bodies, fetch)
	if command == nil {
		t.Fatal("expected something to load")
	}
	if _, isLoaded := command().(LoadedMessage); !isLoaded {
		t.Fatal("expected a LoadedMessage")
	}
}

func TestRenderTransmitsTheImageOnceAndDrawsPlaceholderRows(t *testing.T) {
	gallery, terminal, directory := enabledGallery(t)
	body := "Before\n\n![chart](" + pictureAddress + ")\n\nAfter\n"
	loaded(t, gallery, []string{body}, func(string) ([]byte, error) { return encodedPicture(t, 30, 60), nil })
	sum := sha256.Sum256([]byte(pictureAddress))
	path := filepath.Join(directory, hex.EncodeToString(sum[:])+".png")

	first := gallery.Render(body, 80)
	gallery.Render(body, 80)

	expectedSequences := "\x1b_Ga=t,i=1,f=100,t=f,q=2;" + base64.StdEncoding.EncodeToString([]byte(path)) + "\x1b\\" +
		"\x1b_Ga=p,U=1,i=1,p=1,c=3,r=3,q=2\x1b\\"
	if terminal.String() != expectedSequences {
		t.Fatalf("terminal = %q, expected %q", terminal.String(), expectedSequences)
	}
	var rows []string
	for _, line := range first {
		if strings.ContainsRune(line, ui.ImagePlaceholder) {
			rows = append(rows, line)
		}
	}
	p := string(ui.ImagePlaceholder)
	expectedRows := []string{
		"  \x1b[38;2;0;0;1m\x1b[58;2;0;0;1m" + p + "\u0305\u0305" + p + "\u0305\u030d" + p + "\u0305\u030e\x1b[39m\x1b[59m",
		"  \x1b[38;2;0;0;1m\x1b[58;2;0;0;1m" + p + "\u030d\u0305" + p + "\u030d\u030d" + p + "\u030d\u030e\x1b[39m\x1b[59m",
		"  \x1b[38;2;0;0;1m\x1b[58;2;0;0;1m" + p + "\u030e\u0305" + p + "\u030e\u030d" + p + "\u030e\u030e\x1b[39m\x1b[59m",
	}
	if strings.Join(rows, "\n") != strings.Join(expectedRows, "\n") {
		t.Fatalf("rows = %q, expected %q", rows, expectedRows)
	}
	for _, line := range first {
		if strings.Contains(ansi.Strip(line), "chart") {
			t.Fatalf("the text form is still shown: %q", first)
		}
	}
}

func TestRenderGivesEachWidthItsOwnPlacement(t *testing.T) {
	gallery, terminal, _ := enabledGallery(t)
	body := "![wide](" + pictureAddress + ")"
	loaded(t, gallery, []string{body}, picturesOf(t, 600, 100))
	wideColumns, wideRows := cellSize(600, 100, 0, 120)
	narrowColumns, narrowRows := cellSize(600, 100, 0, 40)

	wide := drawnCells(gallery.Render(body, 120))
	narrow := drawnCells(gallery.Render(body, 40))

	if transmissions := strings.Count(terminal.String(), "a=t,"); transmissions != 1 {
		t.Fatalf("transmissions = %d in %q", transmissions, terminal.String())
	}
	for _, expected := range []string{
		fmt.Sprintf("a=p,U=1,i=1,p=1,c=%d,r=%d,", wideColumns, wideRows),
		fmt.Sprintf("a=p,U=1,i=1,p=2,c=%d,r=%d,", narrowColumns, narrowRows),
	} {
		if !strings.Contains(terminal.String(), expected) {
			t.Fatalf("terminal = %q, expected %q", terminal.String(), expected)
		}
	}
	if !slices.Equal(wide["1/1"], slices.Repeat([]int{wideColumns}, wideRows)) || !slices.Equal(narrow["1/2"], slices.Repeat([]int{narrowColumns}, narrowRows)) {
		t.Fatalf("wide = %v, narrow = %v", wide, narrow)
	}
}

func TestReleaseDeletesEveryTransmittedImageOnce(t *testing.T) {
	gallery, terminal, _ := enabledGallery(t)
	body := "![one](" + firstAddress + ")\n\n![two](" + secondAddress + ")"
	loaded(t, gallery, []string{body}, picturesOf(t, 300, 200))
	gallery.Render(body, 80)
	terminal.Reset()

	gallery.Release()
	gallery.Release()

	first, second := "\x1b_Ga=d,d=I,i=1,q=2\x1b\\", "\x1b_Ga=d,d=I,i=2,q=2\x1b\\"
	if deletions := terminal.String(); deletions != first+second && deletions != second+first {
		t.Fatalf("terminal = %q, expected %q and %q in either order", deletions, first, second)
	}
}

func TestAFailedImageKeepsItsTextFormIsFetchedOnceAndWritesNothingToTheTerminal(t *testing.T) {
	gallery, terminal, _ := enabledGallery(t)
	body := "![broken](" + pictureAddress + ")"
	var fetches atomic.Int32
	fetch := func(string) ([]byte, error) {
		fetches.Add(1)
		return nil, errors.New("not found")
	}

	loaded(t, gallery, []string{body}, fetch)
	again := gallery.Load([]string{body}, fetch)
	rendered := ansi.Strip(strings.Join(gallery.Render(body, 80), "\n"))

	if again != nil || fetches.Load() != 1 {
		t.Fatalf("fetches = %d, second load = %v", fetches.Load(), again)
	}
	if !strings.Contains(rendered, "broken") || !strings.Contains(rendered, pictureAddress) {
		t.Fatalf("rendered = %q", rendered)
	}
	if terminal.Len() != 0 {
		t.Fatalf("terminal = %q", terminal.String())
	}
}

func pngHeaderOf(width, height uint32) []byte {
	header := binary.BigEndian.AppendUint32(nil, width)
	header = binary.BigEndian.AppendUint32(header, height)
	header = append(header, 8, 0, 0, 0, 0)
	chunk := append([]byte("IHDR"), header...)
	encoded := []byte("\x89PNG\r\n\x1a\n")
	encoded = binary.BigEndian.AppendUint32(encoded, uint32(len(header)))
	encoded = append(encoded, chunk...)
	return binary.BigEndian.AppendUint32(encoded, crc32.ChecksumIEEE(chunk))
}

func TestAnImageOfMoreThanFiftyMillionPixelsIsNotDecoded(t *testing.T) {
	gallery, terminal, _ := enabledGallery(t)
	body := "![huge](" + pictureAddress + ")"

	loaded(t, gallery, []string{body}, func(string) ([]byte, error) { return pngHeaderOf(8000, 8000), nil })
	rendered := ansi.Strip(strings.Join(gallery.Render(body, 80), "\n"))

	if !strings.Contains(rendered, "huge") || terminal.Len() != 0 {
		t.Fatalf("rendered = %q, terminal = %q", rendered, terminal.String())
	}
}

func TestRenderGivesTheTextFormWhenDrawingIsOff(t *testing.T) {
	gallery := New()
	body := "![chart](" + pictureAddress + ")"
	fetch := func(string) ([]byte, error) {
		t.Fatal("an image was fetched while drawing is off")
		return nil, nil
	}

	command := gallery.Load([]string{body}, fetch)
	rendered := strings.Join(gallery.Render(body, 80), "\n")

	if command != nil {
		t.Fatal("expected nothing to load")
	}
	if rendered != strings.Join(ui.RenderMarkdown(body, 80), "\n") || !strings.Contains(ansi.Strip(rendered), pictureAddress) {
		t.Fatalf("rendered = %q", rendered)
	}
}

func TestAnImageInALinkIsNeitherFetchedNorDrawn(t *testing.T) {
	gallery, terminal, _ := enabledGallery(t)
	body := "| a |\n| - |\n| [![cell](" + pictureAddress + ")](https://example.test/open) |\n"

	command := gallery.Load([]string{body}, func(string) ([]byte, error) { return encodedPicture(t, 30, 60), nil })
	gallery.Render(body, 80)

	if command != nil || terminal.Len() != 0 {
		t.Fatalf("load = %v, terminal = %q", command, terminal.String())
	}
}

func TestACachedRemoteImageIsUsedInsteadOfFetchingAgain(t *testing.T) {
	directory := t.TempDir()
	body := "![chart](" + pictureAddress + ")"
	var fetches atomic.Int32
	fetch := func(string) ([]byte, error) {
		fetches.Add(1)
		return encodedPicture(t, 30, 60), nil
	}
	first := New()
	_ = first.Enable(&strings.Builder{}, directory)
	loaded(t, first, []string{body}, fetch)
	second := New()
	_ = second.Enable(&strings.Builder{}, directory)

	loaded(t, second, []string{body}, fetch)

	if fetches.Load() != 1 {
		t.Fatalf("fetches = %d", fetches.Load())
	}
}

func TestCellSizeFollowsThePixelWidthAndTheLimits(t *testing.T) {
	for name, example := range map[string]struct {
		pixelWidth, pixelHeight, requestedWidth, availableWidth int
		columns, rows                                           int
	}{
		"a tenth of the pixel width":      {pixelWidth: 300, pixelHeight: 200, availableWidth: 120, columns: 30, rows: 10},
		"the width attribute wins":        {pixelWidth: 800, pixelHeight: 400, requestedWidth: 200, availableWidth: 120, columns: 20, rows: 5},
		"at least one column":             {pixelWidth: 5, pixelHeight: 5, availableWidth: 120, columns: 1, rows: 1},
		"at most the width minus margin":  {pixelWidth: 1000, pixelHeight: 100, availableWidth: 50, columns: 46, rows: 3},
		"at most one hundred columns":     {pixelWidth: 4000, pixelHeight: 400, availableWidth: 300, columns: 100, rows: 5},
		"a tall image is cut to 40 rows":  {pixelWidth: 500, pixelHeight: 5000, availableWidth: 120, columns: 8, rows: 40},
		"a narrow terminal keeps one row": {pixelWidth: 1000, pixelHeight: 10, availableWidth: 3, columns: 1, rows: 1},
	} {
		columns, rows := cellSize(example.pixelWidth, example.pixelHeight, example.requestedWidth, example.availableWidth)

		if columns != example.columns || rows != example.rows {
			t.Errorf("%s: columns, rows = %d, %d; expected %d, %d", name, columns, rows, example.columns, example.rows)
		}
	}
}

func TestSupportedFollowsTheTerminalAndTheSessionEnvironment(t *testing.T) {
	for name, example := range map[string]struct {
		environment map[string]string
		supported   bool
	}{
		"kitty window":           {map[string]string{"KITTY_WINDOW_ID": "1"}, true},
		"kitty terminal name":    {map[string]string{"TERM": "xterm-kitty"}, true},
		"ghostty terminal name":  {map[string]string{"TERM": "xterm-ghostty"}, true},
		"ghostty program":        {map[string]string{"TERM_PROGRAM": "ghostty"}, true},
		"another terminal":       {map[string]string{"TERM": "xterm-256color", "TERM_PROGRAM": "Apple_Terminal"}, false},
		"nothing set":            {map[string]string{}, false},
		"kitty inside tmux":      {map[string]string{"KITTY_WINDOW_ID": "1", "TMUX": "/tmp/tmux-1/default,1,0"}, false},
		"kitty over ssh":         {map[string]string{"TERM": "xterm-kitty", "SSH_CONNECTION": "10.0.0.1 22 10.0.0.2 22"}, false},
		"an empty tmux variable": {map[string]string{"TERM": "xterm-kitty", "TMUX": ""}, true},
	} {
		lookup := func(name string) (string, bool) {
			value, found := example.environment[name]
			return value, found
		}

		if supported := Supported(lookup); supported != example.supported {
			t.Errorf("%s: supported = %v, expected %v", name, supported, example.supported)
		}
	}
}

func TestRenderSizesTheImagesOfADetailsBlockForTheIndentedWidth(t *testing.T) {
	const width = 60
	table := "| a |\n|-|\n| ![](" + pictureAddress + ") |\n"
	body := "<details>\n<summary>Screenshots</summary>\n\n" + table + "\n</details>\n"
	gallery, terminal, _ := enabledGallery(t)
	loaded(t, gallery, []string{body}, picturesOf(t, 1600, 900))

	lines := gallery.Render(body, width)

	assertDrawnAtTransmittedSizes(t, "in a block", lines, terminal.String(), 1, width)
	var indented []string
	for _, line := range gallery.Render(table, width-2) {
		if strings.TrimSpace(ansi.Strip(line)) != "" {
			indented = append(indented, "  "+line)
		}
	}
	if content := lines[1:]; !slices.Equal(content[len(content)-len(indented):], indented) {
		t.Fatalf("content = %q, expected %q", content, indented)
	}
}
