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
	Mailbox   string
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
	Questions(sessionID string) ([]Question, error)
	Answer(question Question, text string) error
}

var registeredExchange Exchange

func RegisterExchange(exchange Exchange) { registeredExchange = exchange }

func availableExchange() Exchange {
	if registeredExchange == nil || !registeredExchange.Available() {
		return nil
	}
	return registeredExchange
}

func isMailbox(address string) bool { return strings.HasPrefix(address, "@") }

func answerFeed(exchange Exchange, provider Provider) plugin.Feed {
	built := map[string]plugin.Event{}
	return plugin.Feed{Name: pluginName + "_answers", Interval: answerInterval, Poll: func() ([]plugin.Event, error) {
		answers, err := exchange.Answers()
		if err != nil {
			return nil, err
		}
		var sessions map[string]Session
		events := make([]plugin.Event, len(answers))
		stillListed := make(map[string]plugin.Event, len(answers))
		for index, answer := range answers {
			event, found := built[answer.ID]
			if !found {
				if sessions == nil {
					sessions = sessionsByID(provider)
				}
				event = answerEvent(answer, sessions[answer.SessionID])
			}
			events[index], stillListed[answer.ID] = event, event
		}
		built = stillListed
		return events, nil
	}}
}

func sessionsByID(provider Provider) map[string]Session {
	sessions, _ := provider.Sessions()
	byID := make(map[string]Session, len(sessions))
	for _, session := range sessions {
		byID[session.ID] = session
	}
	return byID
}

func answerEvent(answer Answer, session Session) plugin.Event {
	summary := ui.FirstLineOfText(answer.Text)
	sessionName, rowKey := session.Name, ""
	if session.ID != "" {
		rowKey = session.key()
	}
	switch {
	case sessionName != "":
		summary = sessionName + ": " + strings.TrimPrefix(summary, sessionName+": ")
	case answer.SessionID != "" || answer.Mailbox != "":
		summary = answer.From + ": " + summary
	}
	detail := answer.Text
	if answer.Mailbox != "" {
		detail += fmt.Sprintf("\n\nTo answer, call message_session with session_id %q.", answer.Mailbox)
	}
	return plugin.Event{Board: pluginName, RowKey: rowKey, Kind: EventSessionReply, Summary: summary, Detail: detail, Time: answer.At, ID: answer.ID}
}

func exchangeAnswerLine(exchange Exchange, sessionName string) string {
	return fmt.Sprintf("To answer, run: %s %q. "+
		"Do not answer with SendMessage: this message did not come from a session that can receive one.",
		exchange.AnswerCommand(), sessionName+": <your answer>")
}
