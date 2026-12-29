package setupform

import (
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/plugin"
)

const (
	backspace = "\x7f"
	enter     = "\r"
	interrupt = "\x03"
	escape    = "\x1b"
)

func typing(keys string) *Questions {
	return New(strings.NewReader(keys), io.Discard)
}

func TestAnInterruptedQuestionEndsAsSetupInterrupted(t *testing.T) {
	for name, key := range map[string]string{"ctrl+c": interrupt, "escape": escape} {
		t.Run(name, func(t *testing.T) {
			questions := typing(key)

			_, err := questions.Confirm("Go on?", true)

			if !errors.Is(err, plugin.ErrSetupInterrupted) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestEscapeClearsTheFilterBeforeItCancelsTheQuestion(t *testing.T) {
	options := []plugin.SetupOption{{Value: "apples", Label: "apples"}, {Value: "pears", Label: "pears"}}
	program := &inline{screen: newTickList("Which?", options, nil)}
	program.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/" + options[0].Label)})

	program.Update(tea.KeyMsg{Type: tea.KeyEscape})
	overAfterFirst := program.over
	program.Update(tea.KeyMsg{Type: tea.KeyEscape})

	if overAfterFirst || !program.over {
		t.Fatalf("over after the first escape = %v, after the second = %v", overAfterFirst, program.over)
	}
}

func TestEnterKeepsTheOptionsThatWereTicked(t *testing.T) {
	options := []plugin.SetupOption{{Value: "apples", Label: "apples"}, {Value: "pears", Label: "pears"}}
	ticked := []string{options[1].Value}
	questions := typing(enter)

	chosen, err := questions.Tick("Which?", options, ticked)

	if err != nil || !slices.Equal(chosen, ticked) {
		t.Fatalf("chosen = %v, error = %v", chosen, err)
	}
}

func TestAnOptionTickedThroughTheFilterJoinsTheTickedOnesItHides(t *testing.T) {
	options := []plugin.SetupOption{{Value: "apples", Label: "apples"}, {Value: "pears", Label: "pears"}}
	ticked := []string{options[0].Value}
	questions := typing("/" + options[1].Label + enter + " " + enter)

	chosen, err := questions.Tick("Which?", options, ticked)

	want := []string{options[0].Value, options[1].Value}
	if err != nil || !slices.Equal(chosen, want) {
		t.Fatalf("chosen = %v, error = %v", chosen, err)
	}
}

func TestTheFilterListsTheBestMatchingLabelsFirst(t *testing.T) {
	options := []plugin.SetupOption{
		{Value: "inside", Label: "spears"},
		{Value: "word", Label: "ripe pears"},
		{Value: "start", Label: "pears"},
		{Value: "scattered", Label: "peach tart"},
	}
	typed := strings.ToUpper("pear")
	questions := typing("/" + typed + enter + " " + "\x1b[B" + " " + enter)

	chosen, err := questions.Tick("Which?", options, nil)

	want := []string{options[1].Value, options[2].Value}
	if err != nil || !slices.Equal(chosen, want) {
		t.Fatalf("chosen = %v, error = %v", chosen, err)
	}
}

func TestARejectedTextCanBeCorrected(t *testing.T) {
	rejected, accepted := "pear", "apple"
	questions := typing(rejected + enter + strings.Repeat(backspace, len(rejected)) + accepted + enter)

	answer, err := questions.Type("Which?", func(answer string) error {
		if answer != accepted {
			return errors.New("not that one")
		}
		return nil
	})

	if err != nil || answer != accepted {
		t.Fatalf("answer = %q, error = %v", answer, err)
	}
}

func TestAListLongerThanTheWindowKeepsTheQuestionInView(t *testing.T) {
	question := "Which?"
	options := make([]plugin.SetupOption, 40)
	for index := range options {
		options[index] = plugin.SetupOption{Value: strconv.Itoa(index), Label: strconv.Itoa(index)}
	}
	program := &inline{screen: newTickList(question, options, nil)}
	window := tea.WindowSizeMsg{Width: 40, Height: 8}

	program.Update(window)
	lines := strings.Split(program.View(), "\n")

	if len(lines) > window.Height || !strings.Contains(lines[0], question) {
		t.Fatalf("%d lines:\n%s", len(lines), program.View())
	}
}

func TestEnterGivesTheDefaultAnswerOfAYesOrNoQuestion(t *testing.T) {
	for name, yesIsDefault := range map[string]bool{"yes": true, "no": false} {
		t.Run(name, func(t *testing.T) {
			questions := typing(enter)

			yes, err := questions.Confirm("Go on?", yesIsDefault)

			if err != nil || yes != yesIsDefault {
				t.Fatalf("answer = %v, error = %v", yes, err)
			}
		})
	}
}
