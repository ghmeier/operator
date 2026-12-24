package agentsessions

import (
	"fmt"
	"regexp"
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
	UserWords UserWords
}

type UserWords struct {
	Text  string
	After string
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

var blockTag = regexp.MustCompile(`(?i)<(\s*/?\s*(?:user_words|agent_words))`)

func quotedUserWords(words UserWords) string {
	if words.Text == "" {
		return ""
	}
	quoted := "\n\nWhat the user last typed in that session:\n" + inBlock("user_words", words.Text)
	if words.After != "" {
		quoted += "\nThey answered this text of the agent there:\n" + inBlock("agent_words", words.After)
	}
	return quoted
}

func inBlock(tag, text string) string {
	return "<" + tag + ">\n" + blockTag.ReplaceAllString(text, `<\$1`) + "\n</" + tag + ">"
}

func answerEvent(answer Answer, sessionName string) plugin.Event {
	summary := ui.FirstLineOfText(answer.Text)
	switch {
	case sessionName != "":
		summary = sessionName + ": " + strings.TrimPrefix(summary, sessionName+": ")
	case answer.SessionID != "" || answer.Mailbox != "":
		summary = answer.From + ": " + summary
	}
	detail := blockTag.ReplaceAllString(answer.Text, `<\$1`) + quotedUserWords(answer.UserWords)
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
