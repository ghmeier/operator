package agentsessions

import (
	"fmt"
	"strings"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

const (
	answerInterval = 5 * time.Second
	exchangeName   = "agent_session"
)

type Answer struct {
	ID        string
	SessionID string
	From      string
	Text      string
	At        time.Time
}

type Exchange interface {
	Available() bool
	Sessions() ([]Session, error)
	Send(sessionID, message string) error
	Answers() ([]Answer, error)
	AnswerCommand() string
}

var registeredExchange Exchange

func RegisterExchange(exchange Exchange) { registeredExchange = exchange }

func availableExchange() Exchange {
	if registeredExchange == nil || !registeredExchange.Available() {
		return nil
	}
	return registeredExchange
}

func answerFeed(exchange Exchange, provider Provider) plugin.Feed {
	return plugin.Feed{Name: pluginName + "_answers", Interval: answerInterval, Poll: func() ([]plugin.Event, error) {
		answers, err := exchange.Answers()
		if err != nil || len(answers) == 0 {
			return nil, err
		}
		names := map[string]string{}
		if sessions, err := provider.Sessions(); err == nil {
			for _, session := range sessions {
				names[session.ID] = session.Name
			}
		}
		events := make([]plugin.Event, len(answers))
		for index, answer := range answers {
			events[index] = answerEvent(answer, names[answer.SessionID])
		}
		return events, nil
	}}
}

func answerEvent(answer Answer, sessionName string) plugin.Event {
	summary := ui.FirstLineOfText(answer.Text)
	switch {
	case sessionName != "":
		summary = sessionName + ": " + strings.TrimPrefix(summary, sessionName+": ")
	case answer.SessionID != "":
		summary = answer.From + ": " + summary
	}
	return plugin.Event{Board: pluginName, Kind: EventSessionReply, Summary: summary, Detail: answer.Text, Time: answer.At, ID: answer.ID}
}

func exchangeAnswerLine(exchange Exchange, sessionName string) string {
	return fmt.Sprintf("To answer, run: %s %q. "+
		"Do not answer with SendMessage: this message did not come from a session that can receive one.",
		exchange.AnswerCommand(), sessionName+": <your answer>")
}
