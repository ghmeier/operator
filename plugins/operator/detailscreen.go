package operator

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

const timestampLayout = "2006-01-02 15:04:05"

type detail struct {
	header string
	body   string
}

func todoDetail(todos []todo) detail {
	titles := make([]string, len(todos))
	var body strings.Builder
	for index, open := range todos {
		titles[index] = open.Title
		if len(todos) > 1 {
			body.WriteString("## " + open.Title + "\n\n")
		}
		body.WriteString(open.Detail + "\n\n")
		if open.PullRequest != "" {
			body.WriteString(open.PullRequest + "\n\n")
		}
		body.WriteString("Raised at " + open.RaisedAt.Local().Format(timestampLayout) + "\n\n")
		if !open.UpdatedAt.Equal(open.RaisedAt) {
			body.WriteString("Updated at " + open.UpdatedAt.Local().Format(timestampLayout) + "\n\n")
		}
	}
	header := strings.Join(titles, " · ")
	if todos[0].Label != "" {
		header += " · " + todos[0].Label
	}
	return detail{header: header, body: body.String()}
}

type detailScreen struct {
	detail    detail
	selection plugin.Selection
	scrollBody
	renderedWidth int
}

func newDetailScreen(selection plugin.Selection, shown detail) *detailScreen {
	screen := &detailScreen{detail: shown, selection: selection, scrollBody: scrollBody{width: 120, height: 30}}
	screen.render()
	return screen
}

func (screen *detailScreen) render() {
	screen.lines = ui.RenderMarkdown(screen.detail.body, screen.width)
	screen.renderedWidth = screen.width
	screen.mouse.Selection.Clear()
}

func (screen *detailScreen) Init() tea.Cmd { return nil }

func (screen *detailScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	next, command := screen.update(message)
	screen.clamp()
	return next, command
}

func (screen *detailScreen) update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case tea.MouseMsg:
		return screen, screen.copySelected(message, screen.selection)
	case tea.KeyMsg:
		return screen.handleKey(message.String())
	}
	return screen, nil
}

func (screen *detailScreen) handleKey(key string) (plugin.Screen, tea.Cmd) {
	screen.mouse.Selection.Clear()
	switch key {
	case "k":
		key = "up"
	case "j":
		key = "down"
	}
	if screen.viewport.Scroll(key, len(screen.lines), screen.rows()) {
		return screen, nil
	}
	if key == "esc" || key == "q" {
		return nil, nil
	}
	return screen, nil
}

func (screen *detailScreen) View(width, height int) string {
	screen.width, screen.height = width, height
	if screen.renderedWidth != width {
		screen.render()
	}
	return strings.Join(append([]string{ui.BoldStyle.Render(screen.detail.header)}, screen.visible()...), "\n")
}

func (screen *detailScreen) Help() []string {
	return []string{"↑/↓", "scroll", "pgup/pgdn", "page"}
}
