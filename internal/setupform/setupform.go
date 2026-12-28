package setupform

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"

	"github.com/ghmeier/operator/internal/plugin"
)

type Questions struct {
	input  io.Reader
	output io.Writer
	theme  *huh.Theme
}

func New(input io.Reader, output io.Writer) *Questions {
	return &Questions{input: input, output: output, theme: huh.ThemeCharm()}
}

func (questions *Questions) Tick(question string, options []plugin.SetupOption, ticked []string) ([]string, error) {
	choices := make([]huh.Option[string], len(options))
	for index, option := range options {
		choices[index] = huh.NewOption(option.Label, option.Value)
	}
	chosen := slices.Clone(ticked)
	// A value set before the options scrolls the list to the first ticked one and hides those above it.
	field := huh.NewMultiSelect[string]().Title(question).Options(choices...).Filterable(false).Value(&chosen)
	// huh draws a list longer than the window one line too tall, and the line cut off is the top one. A
	// blank title gives it one to spare before the question.
	if err := questions.ask(huh.NewGroup(field).Title(" ")); err != nil {
		return nil, err
	}
	questions.record(question, strings.Join(chosen, ", "))
	return chosen, nil
}

func (questions *Questions) Type(question string, check func(answer string) error) (string, error) {
	var answer string
	if err := questions.ask(huh.NewGroup(huh.NewInput().Title(question).Validate(check).Value(&answer))); err != nil {
		return "", err
	}
	questions.record(question, answer)
	return answer, nil
}

func (questions *Questions) Confirm(question string, yesIsDefault bool) (bool, error) {
	yes := yesIsDefault
	if err := questions.ask(huh.NewGroup(huh.NewConfirm().Title(question).Value(&yes))); err != nil {
		return false, err
	}
	answer := "No"
	if yes {
		answer = "Yes"
	}
	questions.record(question, answer)
	return yes, nil
}

func (questions *Questions) ask(group *huh.Group) error {
	err := huh.NewForm(group).
		WithTheme(questions.theme).
		WithInput(questions.input).
		WithOutput(questions.output).
		Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return plugin.ErrSetupInterrupted
	}
	return err
}

func (questions *Questions) record(question, answer string) {
	if strings.TrimSpace(answer) == "" {
		answer = "none"
	}
	fmt.Fprintln(questions.output, question+" "+questions.theme.Focused.SelectedOption.Render(answer))
}
