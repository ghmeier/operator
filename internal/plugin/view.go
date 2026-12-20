package plugin

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/ui"
)

func (m *Model) tableRows() int {
	return m.paneOf(m.active).tableRows()
}

func (m *Model) urgentStatus(board *boardState) (string, bool) {
	switch {
	case m.menuOpen():
		return "", true
	case m.mode == choiceMode:
		return m.choice.line(), true
	case m.mode == confirmMode:
		return ui.KeyStyle.Render(m.question) + "  " + ui.HelpLine("y", "yes", "n", "no"), true
	case board.notice != "" && board.running > 1:
		return fmt.Sprintf("%s (%d running)", board.notice, board.running), true
	case board.notice != "":
		return board.notice, true
	}
	return "", false
}

func (m *Model) statusLine(board *boardState) string {
	if line, found := m.urgentStatus(board); found {
		return line
	}
	status := ui.DimStyle.Render("Loading…")
	if !board.loadedAt.IsZero() || !board.restoredAt.IsZero() {
		freshness := m.freshnessOf(board)
		status = ui.DimStyle.Render(fmt.Sprintf(
			"%d of %d %s · %s · refreshes every %s",
			len(board.visible), len(board.rows), board.spec.RowNoun, freshness, intervalText(m.delayOf(board)),
		))
	}
	if m.toolNotice != "" {
		return m.toolNotice + ui.DimStyle.Render(" · ") + status
	}
	return status
}

func (m *Model) freshnessOf(board *boardState) string {
	if board.loadedAt.IsZero() {
		saved := "saved " + m.savedTimeText(board.restoredAt)
		if board.loading {
			return saved + " · refreshing…"
		}
		return saved
	}
	if board.loading {
		return "refreshing…"
	}
	return "updated " + board.loadedAt.Format("15:04")
}

func (m *Model) savedTimeText(saved time.Time) string {
	now := m.now()
	saved = saved.In(now.Location())
	if saved.YearDay() == now.YearDay() && saved.Year() == now.Year() {
		return saved.Format("15:04")
	}
	return saved.Format("Jan 2 15:04")
}

func intervalText(interval time.Duration) string {
	switch {
	case interval == time.Minute:
		return "minute"
	case interval == time.Second:
		return "second"
	case interval%time.Minute == 0:
		return fmt.Sprintf("%d minutes", interval/time.Minute)
	}
	return fmt.Sprintf("%d seconds", int(interval.Round(time.Second)/time.Second))
}

func (m *Model) help() string {
	switch m.mode {
	case filterMode:
		return ui.HelpLine("esc", "close filters", "q", "quit")
	case confirmMode, choiceMode:
		return ""
	}
	var keysAndLabels []string
	selection, _ := m.current().selection()
	for _, action := range m.current().spec.Actions {
		if label, _ := action.LabelOf(selection); label != "" && action.Takes == "" {
			keysAndLabels = append(keysAndLabels, action.Key, label)
		}
	}
	if len(m.current().facets) > 0 {
		keysAndLabels = append(keysAndLabels, "f", "filters")
	}
	if len(m.tabs[m.currentTab()].boards) > 1 {
		keysAndLabels = append(keysAndLabels, "←/→", "section")
	}
	return m.fittedHelp(keysAndLabels, slices.Concat([]string{"r", "refresh"}, m.tabHelp(), []string{"q", "quit"}))
}

func (m *Model) fittedHelp(own, kept []string) string {
	for len(own) > 0 && ansi.StringWidth(ui.HelpLine(slices.Concat(own, kept)...)) > m.width {
		own = own[:len(own)-2]
	}
	return ui.HelpLine(slices.Concat(own, kept)...)
}

const maxNumberedTabs = 9

func (m *Model) tabBar() string {
	tabs := make([]string, len(m.tabs))
	for index, shown := range m.tabs {
		number := ""
		if index < maxNumberedTabs {
			number = strconv.Itoa(index+1) + " "
		}
		if index == m.currentTab() {
			tabs[index] = ui.SelectedStyle.Render(" " + number + shown.title + " ")
		} else if number != "" {
			tabs[index] = " " + ui.KeyStyle.Render(strings.TrimSpace(number)) + ui.DimStyle.Render(" "+shown.title+" ")
		} else {
			tabs[index] = ui.DimStyle.Render(" " + shown.title + " ")
		}
	}
	return strings.Join(tabs, " ")
}

func (m *Model) tabBarLines() []string {
	if len(m.tabs) < 2 {
		return nil
	}
	return []string{ansi.Truncate(m.tabBar(), m.width, "…")}
}

func (m *Model) tabHelp() []string {
	if len(m.tabs) < 2 {
		return nil
	}
	return []string{"tab", "next tab"}
}

func (m *Model) View() string {
	if open := m.shownScreens(); len(open) > 0 {
		return m.viewOpenScreen(open[len(open)-1])
	}
	lines := m.aboveLines(m.currentTab())
	lines = append(lines, m.renderPanes(m.panesOf(m.currentTab()))...)
	status, help := m.statusLine(m.current()), m.help()
	if screen := m.current().screen; screen != nil {
		status, help = m.screenStatusLine(m.current(), screen), m.paneScreenHelp(screen)
	}
	lines = append(lines, m.bottomLines(status, help)...)
	return strings.Join(lines, "\n")
}

func (m *Model) bottomLines(status, help string) []string {
	return []string{ansi.Truncate(status, m.width, "…"), ansi.Truncate(help, m.width, "…")}
}

func (m *Model) screenStatusLine(board *boardState, screen Screen) string {
	if line, found := m.urgentStatus(board); found {
		return line
	}
	if status := screen.Status(); status != "" {
		return ui.DimStyle.Render(status)
	}
	return ""
}

func (m *Model) screenHelp(screen Screen) string {
	if m.asking() {
		return ""
	}
	return m.fittedHelp(screen.Help(), slices.Concat(m.tabHelp(), []string{"esc", "back"}))
}

func (m *Model) paneScreenHelp(screen Screen) string {
	if m.asking() {
		return ""
	}
	var kept []string
	typing := screenTyping(screen)
	if !typing && len(m.tabs[m.currentTab()].boards) > 1 {
		kept = []string{"←/→", "section"}
	}
	kept = slices.Concat(kept, m.tabHelp())
	if !typing {
		kept = slices.Concat(kept, []string{"q", "quit"})
	}
	return m.fittedHelp(screen.Help(), kept)
}

func fitLines(text string, width, height int) []string {
	lines := strings.Split(text, "\n")
	lines = lines[:min(len(lines), height)]
	for index, line := range lines {
		lines[index] = ansi.Truncate(line, width, "…")
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}

func (m *Model) viewOpenScreen(open openScreen) string {
	lines := m.tabBarLines()
	below := m.bottomLines(m.screenStatusLine(m.boards[open.board], open.screen), m.screenHelp(open.screen))
	if m.menuOpen() {
		below = strings.Split(m.menuView(), "\n")
	}
	height := max(m.height-len(lines)-len(below), 1)
	lines = append(lines, fitLines(open.screen.View(m.width, height), m.width, height)...)
	return strings.Join(append(lines, below...), "\n")
}

const maxNumberedOptions = 9

type keyedOption struct {
	key   string
	label string
}

func (choice *Choice) shownOptions() []keyedOption {
	held := map[string]bool{"esc": true}
	shown := make([]keyedOption, len(choice.Options))
	for index, option := range choice.Options {
		shown[index].label = option.Label
		if option.Key != "" && !held[option.Key] {
			held[option.Key] = true
			shown[index].key = option.Key
		}
	}
	nextNumber := 1
	for index := range shown {
		if shown[index].key != "" {
			continue
		}
		for held[strconv.Itoa(nextNumber)] {
			nextNumber++
		}
		if nextNumber > maxNumberedOptions {
			break
		}
		shown[index].key = strconv.Itoa(nextNumber)
		nextNumber++
	}
	return slices.DeleteFunc(shown, func(option keyedOption) bool { return option.key == "" })
}

func (choice *Choice) line() string {
	options := choice.shownOptions()
	labels := make([]string, len(options))
	for index, option := range options {
		label := option.label
		if label == choice.Current {
			label = ui.BoldStyle.Render(label)
		}
		labels[index] = ui.KeyStyle.Render(option.key) + " " + label
	}
	return ui.KeyStyle.Render(choice.Question) + "  " + strings.Join(labels, "  ") + "  " + ui.HelpLine("esc", "cancel")
}
