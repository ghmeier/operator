package setupform

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

const filterPrompt = "Filter: "

type option struct {
	index int
	label string
}

func (option option) FilterValue() string {
	return option.label
}

type checkboxes struct {
	ticked []bool
}

func (checkboxes) Height() int { return 1 }

func (checkboxes) Spacing() int { return 0 }

func (boxes checkboxes) Update(message tea.Msg, shown *list.Model) tea.Cmd {
	if key, pressed := message.(tea.KeyMsg); pressed && key.String() == " " {
		if current, found := shown.SelectedItem().(option); found {
			boxes.ticked[current.index] = !boxes.ticked[current.index]
		}
	}
	return nil
}

func (boxes checkboxes) Render(out io.Writer, shown list.Model, index int, item list.Item) {
	drawn := item.(option)
	marker, box := " ", "[ ]"
	if index == shown.Index() {
		marker = ui.CursorMarker
	}
	if boxes.ticked[drawn.index] {
		box = ui.GreenStyle.Render("[x]")
	}
	prefix := marker + " " + box + " "
	fmt.Fprint(out, prefix+ansi.Truncate(drawn.label, max(shown.Width()-ansi.StringWidth(prefix), 0), "…"))
}

type tickList struct {
	question      string
	options       []plugin.SetupOption
	ticked        []bool
	list          list.Model
	width, height int
}

func newTickList(question string, options []plugin.SetupOption, ticked []string) *tickList {
	items := make([]list.Item, len(options))
	marked := make([]bool, len(options))
	for index, offered := range options {
		items[index] = option{index: index, label: offered.Label}
		marked[index] = slices.Contains(ticked, offered.Value)
	}
	shown := list.New(items, checkboxes{ticked: marked}, 0, len(items))
	shown.SetShowTitle(false)
	shown.SetShowFilter(false)
	shown.SetShowStatusBar(false)
	shown.SetShowPagination(false)
	shown.SetShowHelp(false)
	shown.DisableQuitKeybindings()
	shown.Filter = labelsContaining
	shown.FilterInput.Prompt = filterPrompt
	shown.FilterInput.PromptStyle = ui.DimStyle
	shown.FilterInput.Cursor.Style = ui.PlainStyle
	shown.FilterInput.Cursor.SetMode(cursor.CursorStatic)
	return &tickList{question: question, options: options, ticked: marked, list: shown}
}

func labelsContaining(typed string, labels []string) []list.Rank {
	var matches []list.Rank
	for index, label := range labels {
		if ui.ContainsIgnoringCase(label, typed) {
			matches = append(matches, list.Rank{Index: index})
		}
	}
	return matches
}

func (ticking *tickList) chosen() []string {
	var chosen []string
	for index, offered := range ticking.options {
		if ticking.ticked[index] {
			chosen = append(chosen, offered.Value)
		}
	}
	return chosen
}

func (ticking *tickList) resize(width, height int) {
	ticking.width, ticking.height = width, height
	ticking.fit()
}

func (ticking *tickList) fit() {
	const countAndHelpLines = 2
	rows := ticking.height - len(wrapped(ticking.question, ticking.width)) - countAndHelpLines
	if ticking.list.FilterState() != list.Unfiltered {
		rows--
	}
	ticking.list.SetSize(ticking.width, max(1, min(len(ticking.options), rows)))
}

func (ticking *tickList) update(message tea.Msg) (answered bool, command tea.Cmd) {
	if key, pressed := message.(tea.KeyMsg); pressed && key.Type == tea.KeyEnter && !ticking.list.SettingFilter() {
		return true, nil
	}
	typed := ticking.list.FilterInput.Value()
	// The list's commands find the matches later, so an enter typed right after the text would
	// accept the matches of an earlier text.
	ticking.list, _ = ticking.list.Update(message)
	if ticking.list.SettingFilter() && ticking.list.FilterInput.Value() != typed {
		ticking.filterNow()
	}
	ticking.fit()
	return false, nil
}

func (ticking *tickList) takesEscape() bool {
	return ticking.list.FilterState() != list.Unfiltered
}

func (ticking *tickList) filterNow() {
	position := ticking.list.FilterInput.Position()
	ticking.list.SetFilterText(ticking.list.FilterInput.Value())
	ticking.list.SetFilterState(list.Filtering)
	ticking.list.FilterInput.SetCursor(position)
}

func (ticking *tickList) view() string {
	lines := styled(wrapped(ticking.question, ticking.width), ui.BoldStyle.Render)
	switch ticking.list.FilterState() {
	case list.Filtering:
		lines = append(lines, ticking.list.FilterInput.View())
	case list.FilterApplied:
		lines = append(lines, ui.DimStyle.Render(filterPrompt)+ticking.list.FilterValue())
	}
	lines = append(lines, ticking.list.View())

	count := fmt.Sprintf("%d of %d ticked", len(ticking.chosen()), len(ticking.options))
	if pages := ticking.list.Paginator; pages.TotalPages > 1 {
		count += fmt.Sprintf(" · page %d of %d", pages.Page+1, pages.TotalPages)
	}
	lines = append(lines, ui.DimStyle.Render(count), ansi.Truncate(ticking.help(), ticking.width, "…"))
	return strings.Join(lines, "\n")
}

func (ticking *tickList) help() string {
	if ticking.list.SettingFilter() {
		if ticking.list.FilterValue() == "" {
			return ui.HelpLine("esc", "clear filter")
		}
		return ui.HelpLine("enter", "apply filter", "esc", "clear filter")
	}
	keys := []string{"↑/↓", "move", "space", "tick"}
	if ticking.list.Paginator.TotalPages > 1 {
		keys = append(keys, "←/→", "page")
	}
	keys = append(keys, "/", "filter", "enter", "accept")
	if ticking.list.IsFiltered() {
		return ui.HelpLine(append(keys, "esc", "clear filter")...)
	}
	return ui.HelpLine(append(keys, "esc", "cancel")...)
}
