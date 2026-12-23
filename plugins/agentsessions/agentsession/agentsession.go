package agentsession

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentsessions"
)

const (
	program = "agent-session"
	mailbox = "@opr"
)

func init() {
	agentsessions.RegisterExchange(exchange{})
}

type exchange struct{}

func (exchange) Available() bool {
	_, err := shell.LookPath(program)
	return err == nil
}

func (exchange) Joined() (map[string]bool, error) {
	var listed struct {
		Sessions []struct {
			ID string `json:"id"`
		} `json:"sessions"`
	}
	if err := read(&listed, "list"); err != nil {
		return nil, err
	}
	joined := make(map[string]bool, len(listed.Sessions))
	for _, session := range listed.Sessions {
		joined[session.ID] = true
	}
	return joined, nil
}

func (exchange) Send(sessionID, message string) error {
	_, err := shell.RunWithInput(message, program, "send", "--from", mailbox, sessionID)
	return err
}

func (exchange) Answers() ([]agentsessions.Answer, error) {
	var inbox struct {
		Messages []struct {
			ID     string    `json:"id"`
			Text   string    `json:"text"`
			SentAt time.Time `json:"sent_at"`
			From   struct {
				Session     string `json:"session"`
				Description string `json:"description"`
			} `json:"from"`
		} `json:"messages"`
	}
	if err := read(&inbox, "inbox", mailbox); err != nil {
		return nil, err
	}
	answers := make([]agentsessions.Answer, len(inbox.Messages))
	for index, message := range inbox.Messages {
		answers[index] = agentsessions.Answer{
			ID: message.ID, SessionID: message.From.Session, From: message.From.Description, Text: message.Text, At: message.SentAt,
		}
	}
	return answers, nil
}

func (exchange) AnswerCommand() string { return program + " send " + mailbox }

func read(result any, arguments ...string) error {
	output, err := shell.Run(append([]string{program}, arguments...)...)
	if err != nil {
		return fmt.Errorf("running %s %s: %w", program, arguments[0], err)
	}
	if err := json.Unmarshal(output, result); err != nil {
		return fmt.Errorf("reading what %s %s printed: %w", program, arguments[0], err)
	}
	return nil
}
