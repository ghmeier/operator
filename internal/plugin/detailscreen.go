package plugin

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/ui"
)

type detailScreen struct {
	header    string
	body      string
	selection Selection
	ScrollBody
	renderedWidth int
}

func NewDetailScreen(selection Selection, header, body string) Screen {
	screen := &detailScreen{header: header, body: body, selection: selection, ScrollBody: ScrollBody{Width: 120, Height: 30}}
	screen.render()
	return screen
}

func (screen *detailScreen) render() {
	screen.Lines = ui.RenderMarkdown(screen.body, screen.Width)
	screen.renderedWidth = screen.Width
	screen.Mouse.Selection.Clear()
}

func (screen *detailScreen) Init() tea.Cmd { return nil }

func (screen *detailScreen) Update(message tea.Msg) (Screen, tea.Cmd) {
	next, command := screen.update(message)
	screen.Clamp()
	return next, command
}

func (screen *detailScreen) update(message tea.Msg) (Screen, tea.Cmd) {
	switch message := message.(type) {
	case tea.MouseMsg:
		return screen, screen.CopySelected(message, screen.selection)
	case tea.KeyMsg:
		return screen.handleKey(message.String())
	}
	return screen, nil
}

func (screen *detailScreen) handleKey(key string) (Screen, tea.Cmd) {
	screen.Mouse.Selection.Clear()
	switch key {
	case "k":
		key = "up"
	case "j":
		key = "down"
	}
	if screen.Viewport.Scroll(key, len(screen.Lines), screen.Rows()) {
		return screen, nil
	}
	if key == "esc" || key == "q" {
		return nil, nil
	}
	return screen, nil
}

func (screen *detailScreen) View(width, height int) string {
	screen.Width, screen.Height = width, height
	if screen.renderedWidth != width {
		screen.render()
	}
	return strings.Join(append([]string{ui.BoldStyle.Render(screen.header)}, screen.Visible()...), "\n")
}

func (screen *detailScreen) Help() []string {
	return []string{"↑/↓", "scroll", "pgup/pgdn", "page"}
}
