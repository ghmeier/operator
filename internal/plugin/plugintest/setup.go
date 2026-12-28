package plugintest

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
)

type SetupAnswer struct {
	Question string
	Answer   any
	Before   func()
}

type SetupQuestions[Option ~struct{ Value, Label string }] struct {
	Echo       io.Writer
	Offered    []Option
	Ticked     []string
	Rejections []string

	t       *testing.T
	answers []SetupAnswer
}

func AnswerSetup[Option ~struct{ Value, Label string }](t *testing.T, answers ...SetupAnswer) *SetupQuestions[Option] {
	questions := &SetupQuestions[Option]{t: t, answers: answers}
	t.Cleanup(func() {
		for _, unused := range questions.answers {
			t.Errorf("the question %q was not asked", unused.Question)
		}
	})
	return questions
}

func (questions *SetupQuestions[Option]) Tick(question string, options []Option, ticked []string) ([]string, error) {
	questions.t.Helper()
	questions.Offered, questions.Ticked = options, ticked
	switch answer := questions.next(question).(type) {
	case error:
		return nil, answer
	case []string:
		return answer, nil
	}
	return slices.Clone(ticked), nil
}

func (questions *SetupQuestions[Option]) Type(question string, check func(answer string) error) (string, error) {
	questions.t.Helper()
	for {
		answer := questions.next(question)
		if err, failed := answer.(error); failed {
			return "", err
		}
		typed, _ := answer.(string)
		if err := check(typed); err != nil {
			questions.Rejections = append(questions.Rejections, err.Error())
			continue
		}
		return typed, nil
	}
}

func (questions *SetupQuestions[Option]) Confirm(question string, yesIsDefault bool) (bool, error) {
	questions.t.Helper()
	switch answer := questions.next(question).(type) {
	case error:
		return false, answer
	case bool:
		return answer, nil
	}
	return yesIsDefault, nil
}

func (questions *SetupQuestions[Option]) next(question string) any {
	questions.t.Helper()
	if len(questions.answers) == 0 || !strings.HasPrefix(question, questions.answers[0].Question) {
		questions.t.Fatalf("unexpected question %q", question)
	}
	answer := questions.answers[0]
	questions.answers = questions.answers[1:]
	if answer.Before != nil {
		answer.Before()
	}
	if questions.Echo != nil {
		fmt.Fprintln(questions.Echo, question)
	}
	return answer.Answer
}
