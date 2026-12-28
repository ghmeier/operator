package setupform

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/ui"
)

type yesOrNo struct {
	question string
	yes      bool
	width    int
}

func (choice *yesOrNo) resize(width, _ int) {
	choice.width = width
}

func (choice *yesOrNo) update(message tea.Msg) (answered bool, command tea.Cmd) {
	key, pressed := message.(tea.KeyMsg)
	if !pressed {
		return false, nil
	}
	switch key.String() {
	case "enter":
		return true, nil
	case "y", "Y":
		choice.yes = true
		return true, nil
	case "n", "N":
		choice.yes = false
		return true, nil
	case "left", "right", "tab", "shift+tab", "h", "l":
		choice.yes = !choice.yes
	}
	return false, nil
}

func (choice *yesOrNo) takesEscape() bool {
	return false
}

func (choice *yesOrNo) view() string {
	button := func(label string, current bool) string {
		if current {
			return ui.CursorMarker + ui.SelectedStyle.Render(" "+label+" ")
		}
		return "  " + label + " "
	}
	lines := styled(wrapped(choice.question, choice.width), ui.BoldStyle.Render)
	lines = append(lines, button("Yes", choice.yes)+"  "+button("No", !choice.yes))
	lines = append(lines, ansi.Truncate(ui.HelpLine("←/→", "choose", "enter", "accept", "esc", "cancel"), choice.width, "…"))
	return strings.Join(lines, "\n")
}
