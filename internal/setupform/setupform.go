package setupform

import (
	"errors"
	"fmt"
	"io"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

type Questions struct {
	input  io.Reader
	output io.Writer
}

func New(input io.Reader, output io.Writer) *Questions {
	return &Questions{input: input, output: output}
}

func (questions *Questions) Tick(question string, options []plugin.SetupOption, ticked []string) ([]string, error) {
	list := newTickList(question, options, ticked)
	if err := questions.ask(list); err != nil {
		return nil, err
	}
	chosen := list.chosen()
	questions.record(question, strings.Join(chosen, ", "))
	return chosen, nil
}

func (questions *Questions) Type(question string, check func(answer string) error) (string, error) {
	field := newTextField(question, check)
	if err := questions.ask(field); err != nil {
		return "", err
	}
	answer := field.input.Value()
	questions.record(question, answer)
	return answer, nil
}

func (questions *Questions) Confirm(question string, yesIsDefault bool) (bool, error) {
	choice := &yesOrNo{question: question, yes: yesIsDefault}
	if err := questions.ask(choice); err != nil {
		return false, err
	}
	answer := "No"
	if choice.yes {
		answer = "Yes"
	}
	questions.record(question, answer)
	return choice.yes, nil
}

func (questions *Questions) ask(screen screen) error {
	program := &inline{screen: screen}
	_, err := tea.NewProgram(program, tea.WithInput(questions.input), tea.WithOutput(questions.output)).Run()
	if errors.Is(err, tea.ErrInterrupted) || err == nil && !program.answered {
		return plugin.ErrSetupInterrupted
	}
	return err
}

func (questions *Questions) record(question, answer string) {
	if strings.TrimSpace(answer) == "" {
		answer = "none"
	}
	fmt.Fprintln(questions.output, question+" "+ui.GreenStyle.Render(answer))
}

type screen interface {
	resize(width, height int)
	update(message tea.Msg) (answered bool, command tea.Cmd)
	view() string
}

type inline struct {
	screen   screen
	sized    bool
	over     bool
	answered bool
}

func (program *inline) Init() tea.Cmd {
	return nil
}

func (program *inline) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	if program.over {
		return program, nil
	}
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		program.sized = true
		program.screen.resize(message.Width, message.Height)
		return program, nil
	case tea.KeyMsg:
		if message.Type == tea.KeyCtrlC {
			program.over = true
			return program, tea.Quit
		}
		// Keys typed quickly arrive as one message, which matches no key binding.
		if message.Type == tea.KeyRunes && !message.Paste && len(message.Runes) > 1 {
			var commands []tea.Cmd
			for _, character := range message.Runes {
				_, command := program.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{character}, Alt: message.Alt})
				commands = append(commands, command)
			}
			return program, tea.Batch(commands...)
		}
	}
	answered, command := program.screen.update(message)
	if answered {
		program.over, program.answered = true, true
		return program, tea.Quit
	}
	return program, command
}

func (program *inline) View() string {
	// A frame drawn before the window size is known can be taller than the window.
	if program.over || !program.sized {
		return ""
	}
	return program.screen.view()
}

func wrapped(text string, width int) []string {
	return strings.Split(ansi.Wrap(text, max(width, 1), ""), "\n")
}

func styled(lines []string, render func(...string) string) []string {
	for index, line := range lines {
		lines[index] = render(line)
	}
	return lines
}
