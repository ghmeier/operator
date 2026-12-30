package images

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/ui"
)

const (
	maximumPixels      = 50_000_000
	concurrentFetches  = 4
	cacheLifetime      = 30 * 24 * time.Hour
	tokenPrefix        = "oprimage"
	directoryPermitted = 0o700
	filePermitted      = 0o600
)

type LoadedMessage struct{}

type entry struct {
	loaded bool
	path   string
	width  int
	height int
}

type cellDimensions struct {
	columns int
	rows    int
}

type terminalImage struct {
	id         uint32
	placements map[cellDimensions]uint32
}

type Gallery struct {
	mutex     sync.Mutex
	output    io.Writer
	directory string
	entries   map[string]*entry
	sent      map[string]*terminalImage
}

func New() *Gallery {
	return &Gallery{entries: map[string]*entry{}, sent: map[string]*terminalImage{}}
}

func (gallery *Gallery) Enable(output io.Writer, cacheDirectory string) error {
	if err := os.MkdirAll(cacheDirectory, directoryPermitted); err != nil {
		return err
	}
	removeStale(cacheDirectory)
	gallery.mutex.Lock()
	defer gallery.mutex.Unlock()
	gallery.output, gallery.directory = output, cacheDirectory
	return nil
}

func removeStale(directory string) {
	files, err := os.ReadDir(directory)
	if err != nil {
		return
	}
	for _, file := range files {
		if info, err := file.Info(); err == nil && time.Since(info.ModTime()) > cacheLifetime {
			_ = os.Remove(filepath.Join(directory, file.Name()))
		}
	}
}

func (gallery *Gallery) Load(bodies []string, fetch func(address string) ([]byte, error)) tea.Cmd {
	gallery.mutex.Lock()
	defer gallery.mutex.Unlock()
	if gallery.output == nil {
		return nil
	}
	var addresses []string
	for _, body := range bodies {
		for _, image := range ui.MarkdownImages(body) {
			if _, known := gallery.entries[image.Address]; known || image.InLink {
				continue
			}
			gallery.entries[image.Address] = &entry{}
			addresses = append(addresses, image.Address)
		}
	}
	if len(addresses) == 0 {
		return nil
	}
	directory := gallery.directory
	return func() tea.Msg {
		var group sync.WaitGroup
		slots := make(chan struct{}, concurrentFetches)
		for _, address := range addresses {
			group.Add(1)
			slots <- struct{}{}
			go func() {
				defer group.Done()
				defer func() { <-slots }()
				loaded, err := fetchAndStore(directory, address, fetch)
				gallery.mutex.Lock()
				defer gallery.mutex.Unlock()
				if err == nil {
					*gallery.entries[address] = loaded
				}
			}()
		}
		group.Wait()
		return LoadedMessage{}
	}
}

func isRemote(address string) bool {
	return strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://")
}

func fetchAndStore(directory, address string, fetch func(string) ([]byte, error)) (entry, error) {
	sum := sha256.Sum256([]byte(address))
	path := filepath.Join(directory, hex.EncodeToString(sum[:])+".png")
	if isRemote(address) {
		if cached, err := os.ReadFile(path); err == nil {
			if config, err := decodeConfig(cached); err == nil {
				return entry{loaded: true, path: path, width: config.Width, height: config.Height}, nil
			}
		}
	}
	data, err := fetch(address)
	if err != nil {
		return entry{}, err
	}
	config, err := decodeConfig(data)
	if err != nil {
		return entry{}, err
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return entry{}, err
	}
	if err := writePNG(directory, path, decoded); err != nil {
		return entry{}, err
	}
	return entry{loaded: true, path: path, width: config.Width, height: config.Height}, nil
}

func decodeConfig(data []byte) (image.Config, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return config, err
	}
	if config.Width < 1 || config.Height < 1 {
		return config, errors.New("the image has no pixels")
	}
	if config.Width*config.Height > maximumPixels {
		return config, fmt.Errorf("the image has %d by %d pixels, more than the %d allowed", config.Width, config.Height, maximumPixels)
	}
	return config, nil
}

func writePNG(directory, path string, decoded image.Image) error {
	temporary, err := os.CreateTemp(directory, "*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	if err := temporary.Chmod(filePermitted); err != nil {
		temporary.Close()
		return err
	}
	if err := png.Encode(temporary, decoded); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}

func (gallery *Gallery) Render(body string, width int) []string {
	if !gallery.enabled() {
		return ui.RenderMarkdown(body, width)
	}
	return ui.RenderWithDetails(body, width, gallery.renderWithImages)
}

func (gallery *Gallery) renderWithImages(body string, width int) []string {
	prefix := tokenPrefix
	for strings.Contains(body, prefix) {
		prefix += "x"
	}
	images := ui.MarkdownImages(body)
	rowsByToken := map[string][]string{}
	var tokens []replacement
	for index, image := range images {
		if image.InTableRow || image.InLink {
			continue
		}
		picture, loaded := gallery.picture(image.Address)
		if !loaded {
			continue
		}
		columns, rows := cellSize(picture.width, picture.height, image.Width, width)
		token := fmt.Sprintf("%s%dx", prefix, index)
		rowsByToken[token] = gallery.placeholderRows(image.Address, picture.path, columns, rows)
		tokens = append(tokens, replacement{start: image.Start, end: image.End, text: "\n\n" + token + "\n\n"})
	}
	tables := gallery.imageTables(body, images, width)
	var rendered []string
	for narrowed := true; narrowed; narrowed = tables.narrowToColumns(rendered) {
		rendered = ui.RenderMarkdown(replaced(body, slices.Concat(tokens, tables.replacements(body))), width)
	}
	rendered = gallery.drawTableImages(tables, rendered)
	if len(rowsByToken) == 0 {
		return rendered
	}
	var lines []string
	for _, line := range rendered {
		plain := ansi.Strip(line)
		drawn := false
		for token, rows := range rowsByToken {
			if strings.Contains(plain, token) {
				indentation := strings.Repeat(" ", len(plain)-len(strings.TrimLeft(plain, " ")))
				for _, row := range rows {
					lines = append(lines, indentation+row)
				}
				drawn = true
				break
			}
		}
		if !drawn {
			lines = append(lines, line)
		}
	}
	return lines
}

type replacement struct {
	start, end int
	text       string
}

func replaced(body string, replacements []replacement) string {
	slices.SortFunc(replacements, func(first, second replacement) int {
		return cmp.Or(first.start-second.start, first.end-second.end)
	})
	var rewritten strings.Builder
	consumed := 0
	for _, change := range replacements {
		rewritten.WriteString(body[consumed:change.start])
		rewritten.WriteString(change.text)
		consumed = change.end
	}
	rewritten.WriteString(body[consumed:])
	return rewritten.String()
}

func (gallery *Gallery) enabled() bool {
	gallery.mutex.Lock()
	defer gallery.mutex.Unlock()
	return gallery.output != nil
}

func (gallery *Gallery) picture(address string) (entry, bool) {
	gallery.mutex.Lock()
	defer gallery.mutex.Unlock()
	found, known := gallery.entries[address]
	if !known || !found.loaded {
		return entry{}, false
	}
	return *found, true
}

func (gallery *Gallery) placeholderRows(address, path string, columns, rows int) []string {
	imageID, placementID := gallery.place(address, path, cellDimensions{columns: columns, rows: rows})
	colors := fmt.Sprintf("\x1b[38;2;%sm\x1b[58;2;%sm", idColor(imageID), idColor(placementID))
	lines := make([]string, rows)
	for row := range lines {
		var line strings.Builder
		line.WriteString(colors)
		for column := range columns {
			line.WriteRune(ui.ImagePlaceholder)
			line.WriteRune(diacritics[row])
			line.WriteRune(diacritics[column])
		}
		line.WriteString("\x1b[39m\x1b[59m")
		lines[row] = line.String()
	}
	return lines
}

func (gallery *Gallery) place(address, path string, size cellDimensions) (imageID, placementID uint32) {
	gallery.mutex.Lock()
	defer gallery.mutex.Unlock()
	image, transmitted := gallery.sent[address]
	if !transmitted {
		image = &terminalImage{id: uint32(len(gallery.sent) + 1), placements: map[cellDimensions]uint32{}}
		gallery.sent[address] = image
		encodedPath := base64.StdEncoding.EncodeToString([]byte(path))
		_, _ = fmt.Fprintf(gallery.output, "\x1b_Ga=t,i=%d,f=100,t=f,q=2;%s\x1b\\", image.id, encodedPath)
	}
	placementID, placed := image.placements[size]
	if !placed {
		placementID = uint32(len(image.placements) + 1)
		image.placements[size] = placementID
		_, _ = fmt.Fprintf(gallery.output, "\x1b_Ga=p,U=1,i=%d,p=%d,c=%d,r=%d,q=2\x1b\\", image.id, placementID, size.columns, size.rows)
	}
	return image.id, placementID
}

func idColor(id uint32) string {
	return fmt.Sprintf("%d;%d;%d", id>>16&0xff, id>>8&0xff, id&0xff)
}

func (gallery *Gallery) Release() {
	gallery.mutex.Lock()
	defer gallery.mutex.Unlock()
	for _, image := range gallery.sent {
		_, _ = fmt.Fprintf(gallery.output, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", image.id)
	}
	clear(gallery.sent)
}
