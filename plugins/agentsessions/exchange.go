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
		events := make([]plugin.Event, len(answers))
		stillListed := make(map[string]plugin.Event, len(answers))
		var unbuilt []int
		for index, answer := range answers {
			if event, found := built[answer.ID]; found {
				events[index], stillListed[answer.ID] = event, event
			} else {
				unbuilt = append(unbuilt, index)
			}
		}
		if len(unbuilt) > 0 {
			sessions, err := provider.Sessions()
			names := map[string]string{}
			for _, session := range sessions {
				names[session.ID] = session.Name
			}
			for _, index := range unbuilt {
				answer := answers[index]
				events[index] = answerEvent(answer, names[answer.SessionID])
				if err == nil {
					stillListed[answer.ID] = events[index]
				}
			}
		}
		built = stillListed
		return events, nil
	}}
}

func answerEvent(answer Answer, sessionName string) plugin.Event {
	summary := ui.FirstLineOfText(answer.Text)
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
	return plugin.Event{Board: pluginName, Kind: EventSessionReply, Summary: summary, Detail: detail, Time: answer.At, ID: answer.ID}
}

func exchangeAnswerLine(exchange Exchange, sessionName string) string {
	return fmt.Sprintf("To answer, run: %s %q. "+
		"Do not answer with SendMessage: this message did not come from a session that can receive one.",
		exchange.AnswerCommand(), sessionName+": <your answer>")
}
