package setupform

import (
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/ui"
)

type textField struct {
	question  string
	check     func(answer string) error
	input     textinput.Model
	rejection string
	width     int
}

func newTextField(question string, check func(answer string) error) *textField {
	input := textinput.New()
	input.Prompt = "> "
	input.PromptStyle = ui.KeyStyle
	input.Cursor.SetMode(cursor.CursorStatic)
	input.Focus()
	return &textField{question: question, check: check, input: input}
}

func (field *textField) resize(width, _ int) {
	field.width = width
	field.input.Width = max(width-len(field.input.Prompt)-1, 1)
	// Setting the cursor is what makes the input scroll to the new width.
	field.input.SetCursor(field.input.Position())
}

func (field *textField) update(message tea.Msg) (answered bool, command tea.Cmd) {
	if key, pressed := message.(tea.KeyMsg); pressed && key.Type == tea.KeyEnter {
		if err := field.check(field.input.Value()); err != nil {
			field.rejection = err.Error()
			return false, nil
		}
		return true, nil
	}
	typed := field.input.Value()
	field.input, command = field.input.Update(message)
	if field.input.Value() != typed {
		field.rejection = ""
	}
	return false, command
}

func (field *textField) takesEscape() bool {
	return false
}

func (field *textField) view() string {
	lines := styled(wrapped(field.question, field.width), ui.BoldStyle.Render)
	lines = append(lines, field.input.View())
	if field.rejection != "" {
		lines = append(lines, styled(wrapped(ui.Printable(field.rejection), field.width), ui.RedStyle.Render)...)
	}
	lines = append(lines, ansi.Truncate(ui.HelpLine("enter", "accept", "esc", "cancel"), field.width, "…"))
	return strings.Join(lines, "\n")
}
