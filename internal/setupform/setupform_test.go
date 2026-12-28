package setupform

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
)

const (
	enter     = "\r"
	interrupt = "\x03"
)

func typing(keys string) *Questions {
	return New(strings.NewReader(keys), io.Discard)
}

func TestAnInterruptedQuestionEndsAsSetupInterrupted(t *testing.T) {
	questions := typing(interrupt)

	_, err := questions.Confirm("Go on?", true)

	if !errors.Is(err, plugin.ErrSetupInterrupted) {
		t.Fatalf("error = %v", err)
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
