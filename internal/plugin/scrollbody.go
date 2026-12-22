package plugin

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/ui"
)

type ScrollBody struct {
	Width    int
	Height   int
	Lines    []string
	Viewport ui.Viewport
	Mouse    ui.LineMouse
}

func (body *ScrollBody) Rows() int {
	return max(body.Height-1, 1)
}

func (body *ScrollBody) Clamp() {
	body.Viewport.Clamp(len(body.Lines), body.Rows())
}

func (body *ScrollBody) Visible() []string {
	shown := body.Viewport.Visible(body.Lines, body.Rows())
	return body.Mouse.Selection.Highlighted(shown, body.Viewport.Offset, body.Width)
}

func (body *ScrollBody) CopySelected(message tea.MouseMsg, selection Selection) tea.Cmd {
	if text, copied := body.Mouse.HandleScrolled(message, &body.Viewport, body.Rows(), body.Lines); copied {
		return selection.Run(Effect{Copy: text})
	}
	return nil
}

func (body *ScrollBody) Status() string {
	return body.Viewport.Position(len(body.Lines), body.Rows())
}
