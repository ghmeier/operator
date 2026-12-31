package agentsessions

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

type Question struct {
	Address  string           `json:"address"`
	Text     string           `json:"text"`
	Detail   string           `json:"detail"`
	Options  []QuestionOption `json:"options"`
	Multiple bool             `json:"multiple"`
	FreeText bool             `json:"free_text"`
}

type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

const settlingTime = 500 * time.Millisecond

func answerAction(provider combinedProvider) plugin.Action {
	return plugin.Action{
		Key:   "a",
		Label: "answer",
		Applies: func(selection plugin.Selection) bool {
			row, isSession := selection.Row.(Row)
			return isSession && row.Session.Status == StatusBlocked && row.Session.Provider != exchangeName
		},
		Run: func(selection plugin.Selection) plugin.Effect {
			return plugin.Effect{Screen: newQuestionScreen(provider, selection, selection.Row.(Row).Session)}
		},
	}
}

type questionsLoadedMessage struct {
	screen    *questionScreen
	questions []Question
	err       error
}

type questionAnsweredMessage struct {
	screen *questionScreen
	err    error
}

type questionScreen struct {
	plugin.ScrollBody
	provider  combinedProvider
	selection plugin.Selection
	session   Session

	questions []Question
	standing  string
	failure   string
	answering bool
	closed    bool

	readToEnd bool
	quietFrom time.Time
	chosen    []int
}

func newQuestionScreen(provider combinedProvider, selection plugin.Selection, session Session) *questionScreen {
	return &questionScreen{
		provider: provider, selection: selection, session: session, standing: "Loading…",
		ScrollBody: plugin.ScrollBody{Width: 120, Height: 30},
	}
}

func (screen *questionScreen) Init() tea.Cmd {
	return func() tea.Msg {
		questions, err := screen.provider.exchange.Questions(screen.session.ID)
		return questionsLoadedMessage{screen: screen, questions: questions, err: err}
	}
}

func (screen *questionScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case questionsLoadedMessage:
		if message.screen != screen {
			return screen, nil
		}
		screen.show(message.questions)
		screen.standing, screen.failure, screen.answering = screen.failure, "", false
		if message.err != nil {
			screen.standing = ui.FirstLine(message.err)
		} else if len(message.questions) == 0 && screen.standing == "" {
			screen.standing = "This one can be answered only in the session's own window."
		}
	case questionAnsweredMessage:
		if message.screen != screen {
			return screen, nil
		}
		if message.err != nil {
			screen.failure = "Not answered: " + ui.FirstLine(message.err)
			return screen, screen.Init()
		}
		screen.answering = false
		screen.show(screen.questions[1:])
		if len(screen.questions) == 0 {
			return nil, screen.selection.Run(plugin.Effect{Refresh: true})
		}
	case tea.MouseMsg:
		return screen, screen.CopySelected(message, screen.selection)
	case tea.KeyMsg:
		return screen.handleKey(message.String())
	}
	return screen, nil
}

func (screen *questionScreen) show(questions []Question) {
	screen.questions, screen.standing, screen.chosen = questions, "", nil
	screen.readToEnd, screen.quietFrom, screen.Viewport.Offset = false, ui.Now(), 0
}

func (screen *questionScreen) handleKey(key string) (plugin.Screen, tea.Cmd) {
	screen.Mouse.Selection.Clear()
	if key == "esc" || key == "q" {
		screen.closed = true
		return nil, nil
	}
	if screen.Viewport.Scroll(key, len(screen.Lines), screen.Rows()) {
		screen.Clamp()
		return screen, nil
	}
	if len(screen.questions) == 0 || screen.answering {
		return screen, nil
	}
	return screen, screen.choose(screen.questions[0], key)
}

func (screen *questionScreen) choose(question Question, key string) tea.Cmd {
	if key == "t" && question.FreeText {
		return screen.selection.Run(editMessage(screen.selection, "", func(text string) tea.Cmd { return screen.sendWritten(question, text) }))
	}
	number, err := strconv.Atoi(key)
	picks := err == nil && number >= 1 && number <= len(question.Options)
	confirms := key == "enter" && len(screen.chosen) > 0
	if !picks && !confirms {
		return nil
	}
	if now := ui.Now(); len(screen.chosen) == 0 && now.Sub(screen.quietFrom) < settlingTime {
		screen.quietFrom = now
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
		return screen.send(question, strings.Join(labels, ", "))
	case !question.Multiple:
		return screen.send(question, question.Options[number-1].Label)
	}
	if index := slices.Index(screen.chosen, number-1); index >= 0 {
		screen.chosen = slices.Delete(screen.chosen, index, index+1)
	} else {
		screen.chosen = append(screen.chosen, number-1)
	}
	return nil
}

func (screen *questionScreen) sendWritten(question Question, text string) tea.Cmd {
	if screen.closed || screen.answering || len(screen.questions) == 0 || screen.questions[0].Address != question.Address {
		return screen.selection.Run(plugin.Effect{Notice: "Nothing sent: that question is no longer open here"})
	}
	return screen.send(question, strings.TrimSpace(text))
}

func (screen *questionScreen) send(question Question, text string) tea.Cmd {
	screen.answering, screen.standing = true, "Answering…"
	return func() tea.Msg {
		err := screen.provider.exchange.Answer(question, text)
		if err == nil {
			screen.provider.recordMessage(screen.session, text, question.Text+"\n\n"+text)
		}
		return questionAnsweredMessage{screen: screen, err: err}
	}
}

func (screen *questionScreen) View(width, height int) string {
	screen.Width, screen.Height = width, height-1
	screen.Lines = screen.draw()
	screen.Clamp()
	screen.readToEnd = len(screen.questions) > 0 && (screen.readToEnd || screen.Viewport.Offset >= len(screen.Lines)-screen.Rows())
	header := []string{ui.BoldStyle.Render(ui.Printable(screen.session.Name)), ui.DimStyle.Render(ui.Printable(screen.standing))}
	return strings.Join(append(header, screen.Visible()...), "\n")
}

func (screen *questionScreen) draw() []string {
	if len(screen.questions) == 0 || screen.answering {
		return nil
	}
	question := screen.questions[0]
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

func (screen *questionScreen) Typing() bool { return true }

func (screen *questionScreen) Help() []string {
	if len(screen.questions) == 0 || screen.answering {
		return nil
	}
	help := []string{"1–9", "choose"}
	question := screen.questions[0]
	if question.Multiple {
		help = append(help, "enter", "answer")
	}
	if question.FreeText {
		help = append(help, "t", "type an answer")
	}
	return append(help, "↑/↓", "scroll")
}
