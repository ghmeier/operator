package agentsessions

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

type Prompt struct {
	ID        string           `json:"id"`
	Questions []PromptQuestion `json:"questions"`
}

type PromptQuestion struct {
	Text     string         `json:"text"`
	Detail   string         `json:"detail"`
	Options  []PromptOption `json:"options"`
	Multiple bool           `json:"multiple"`
	FreeText bool           `json:"free_text"`
}

type PromptOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

func answerPromptAction(exchange Exchange) plugin.Action {
	return plugin.Action{
		Key:   "a",
		Label: "answer",
		Applies: func(selection plugin.Selection) bool {
			row, isSession := selection.Row.(Row)
			return isSession && row.Session.Status == StatusBlocked && row.Session.Provider != exchangeName
		},
		Run: func(selection plugin.Selection) plugin.Effect {
			return plugin.Effect{Screen: newPromptScreen(exchange, selection, selection.Row.(Row).Session)}
		},
	}
}

type promptLoadedMessage struct {
	screen *promptScreen
	prompt *Prompt
	err    error
}

type promptAnsweredMessage struct {
	screen *promptScreen
	err    error
}

type promptScreen struct {
	plugin.ScrollBody
	exchange  Exchange
	selection plugin.Selection
	session   Session

	prompt    *Prompt
	standing  string
	answering bool
	readToEnd bool

	answers []string
	chosen  []int
}

func newPromptScreen(exchange Exchange, selection plugin.Selection, session Session) *promptScreen {
	return &promptScreen{
		exchange: exchange, selection: selection, session: session, standing: "Loading…",
		ScrollBody: plugin.ScrollBody{Width: 120, Height: 30},
	}
}

func (screen *promptScreen) Init() tea.Cmd {
	return func() tea.Msg {
		prompt, err := screen.exchange.OpenPrompt(screen.session.ID)
		return promptLoadedMessage{screen: screen, prompt: prompt, err: err}
	}
}

func (screen *promptScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case promptLoadedMessage:
		if message.screen == screen {
			screen.show(message)
		}
	case promptAnsweredMessage:
		if message.screen != screen {
			return screen, nil
		}
		if message.err == nil {
			return nil, screen.selection.Run(plugin.Effect{Refresh: true})
		}
		screen.answering, screen.standing = false, "Not answered: "+ui.FirstLine(message.err)
	case tea.MouseMsg:
		return screen, screen.CopySelected(message, screen.selection)
	case tea.KeyMsg:
		return screen.handleKey(message.String())
	}
	return screen, nil
}

func (screen *promptScreen) show(message promptLoadedMessage) {
	switch {
	case message.err != nil:
		screen.standing = ui.FirstLine(message.err)
	case message.prompt == nil || len(message.prompt.Questions) == 0:
		screen.standing = "This one can be answered only in the session's own window."
	default:
		screen.prompt, screen.standing = message.prompt, ""
	}
}

func (screen *promptScreen) handleKey(key string) (plugin.Screen, tea.Cmd) {
	screen.Mouse.Selection.Clear()
	if key == "esc" || key == "q" {
		return nil, nil
	}
	if screen.Viewport.Scroll(key, len(screen.Lines), screen.Rows()) {
		screen.Clamp()
		return screen, nil
	}
	if screen.prompt == nil || screen.answering {
		return screen, nil
	}
	return screen, screen.choose(screen.prompt.Questions[len(screen.answers)], key)
}

func (screen *promptScreen) choose(question PromptQuestion, key string) tea.Cmd {
	if key == "t" && question.FreeText {
		return screen.selection.Run(editMessage(screen.selection, "", func(text string) tea.Cmd { return screen.answer(strings.TrimSpace(text)) }))
	}
	number, err := strconv.Atoi(key)
	picks := err == nil && number >= 1 && number <= len(question.Options)
	confirms := key == "enter" && len(screen.chosen) > 0
	if !picks && !confirms {
		return nil
	}
	if !screen.readToEnd {
		screen.standing = "Read to the end before you choose."
		return nil
	}
	screen.standing = ""
	switch {
	case confirms:
		slices.Sort(screen.chosen)
		labels := make([]string, len(screen.chosen))
		for index, option := range screen.chosen {
			labels[index] = question.Options[option].Label
		}
		return screen.answer(strings.Join(labels, ", "))
	case !question.Multiple:
		return screen.answer(question.Options[number-1].Label)
	}
	if index := slices.Index(screen.chosen, number-1); index >= 0 {
		screen.chosen = slices.Delete(screen.chosen, index, index+1)
	} else {
		screen.chosen = append(screen.chosen, number-1)
	}
	return nil
}

func (screen *promptScreen) answer(text string) tea.Cmd {
	answers := append(screen.answers, text)
	screen.answers, screen.chosen, screen.readToEnd, screen.Viewport.Offset = answers, nil, false, 0
	if len(answers) < len(screen.prompt.Questions) {
		return nil
	}
	screen.answers, screen.answering, screen.standing = nil, true, "Answering…"
	exchange, id := screen.exchange, screen.prompt.ID
	return func() tea.Msg { return promptAnsweredMessage{screen: screen, err: exchange.AnswerPrompt(id, answers)} }
}

func (screen *promptScreen) View(width, height int) string {
	screen.Width, screen.Height = width, height-1
	screen.Lines = screen.draw()
	screen.Clamp()
	screen.readToEnd = screen.prompt != nil && (screen.readToEnd || screen.Viewport.Offset >= len(screen.Lines)-screen.Rows())
	header := []string{ui.BoldStyle.Render(ui.Printable(screen.session.Name)), ui.DimStyle.Render(ui.Printable(screen.standing))}
	return strings.Join(append(header, screen.Visible()...), "\n")
}

func (screen *promptScreen) draw() []string {
	if screen.prompt == nil || screen.answering {
		return nil
	}
	question := screen.prompt.Questions[len(screen.answers)]
	wrapped := func(text string) []string { return ui.WrapIndented(withHiddenCharactersShown(text), screen.Width) }
	lines := append(wrapped(question.Text), "")
	if question.Detail != "" {
		lines = append(append(lines, wrapped(question.Detail)...), "")
	}
	for index, option := range question.Options {
		mark := ""
		if question.Multiple {
			mark = "[ ] "
			if slices.Contains(screen.chosen, index) {
				mark = "[x] "
			}
		}
		lines = append(lines, wrapped(fmt.Sprintf("%d  %s%s", index+1, mark, option.Label))...)
		if option.Description != "" {
			lines = append(lines, wrapped("   "+option.Description)...)
		}
	}
	return lines
}

func withHiddenCharactersShown(text string) string {
	var shown strings.Builder
	for _, character := range text {
		if character != '\n' && character != '\t' && (unicode.IsControl(character) || unicode.Is(unicode.Cf, character)) {
			fmt.Fprintf(&shown, "<U+%04X>", character)
			continue
		}
		shown.WriteRune(character)
	}
	return shown.String()
}

func (screen *promptScreen) Typing() bool { return true }

func (screen *promptScreen) Help() []string {
	if screen.prompt == nil || screen.answering {
		return nil
	}
	help := []string{"1–9", "choose"}
	question := screen.prompt.Questions[len(screen.answers)]
	if question.Multiple {
		help = append(help, "enter", "answer")
	}
	if question.FreeText {
		help = append(help, "t", "type an answer")
	}
	return append(help, "↑/↓", "scroll")
}
