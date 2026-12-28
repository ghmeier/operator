package agentsession

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentsessions"
)

const (
	program = "ase"
	mailbox = "@opr"
)

func init() {
	agentsessions.RegisterExchange(exchange{})
}

type exchange struct{}

func (exchange) SetupPrograms() []plugin.SetupProgram {
	return []plugin.SetupProgram{{
		Name:           program,
		Purpose:        "messages your sessions, also those on your other devices",
		Install:        "brew install --cask ghmeier/tap/ase, or download it from https://github.com/ghmeier/agent-session/releases",
		InstallCommand: []string{"brew", "install", "--cask", "ghmeier/tap/ase"},
		Update:         "brew upgrade --cask ghmeier/tap/ase, or the way you installed it",
		CheckCommand:   []string{program, "setup", "--check"},
		SetupCommand:   []string{program, "setup"},
		UnknownCommand: `there is no command "setup"`,
		NeedsOneOf:     []string{"claude", "codex"},
	}}
}

func (exchange) Available() bool {
	_, err := shell.LookPath(program)
	return err == nil
}

func (exchange) Sessions() ([]agentsessions.Session, error) {
	var listed struct {
		Sessions []struct {
			ID           string                               `json:"id"`
			Name         string                               `json:"name"`
			Repository   string                               `json:"repository"`
			Branch       string                               `json:"branch"`
			Status       string                               `json:"status"`
			LastActive   time.Time                            `json:"last_active"`
			PullRequests []agentsessions.PullRequestReference `json:"pull_requests"`
			Documents    []agentsessions.DocumentReference    `json:"documents"`
			LastReply    struct {
				Text string    `json:"text"`
				At   time.Time `json:"at"`
			} `json:"last_reply"`
		} `json:"sessions"`
	}
	if err := read(&listed, "list"); err != nil {
		return nil, err
	}
	sessions := make([]agentsessions.Session, len(listed.Sessions))
	for index, session := range listed.Sessions {
		sessions[index] = agentsessions.Session{
			ID: session.ID, Name: session.Name, Repository: session.Repository, Branch: session.Branch,
			Status: statusOf(session.Status), LastActive: session.LastActive, LastReply: agentsessions.Reply(session.LastReply),
			PullRequests: session.PullRequests, WorksOn: session.PullRequests, Documents: session.Documents,
		}
	}
	return sessions, nil
}

func statusOf(status string) agentsessions.Status {
	switch known := agentsessions.Status(status); known {
	case agentsessions.StatusIdle, agentsessions.StatusBusy, agentsessions.StatusBlocked:
		return known
	}
	return agentsessions.StatusUnknown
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
				Mailbox     string `json:"mailbox"`
				Device      string `json:"device"`
				Description string `json:"description"`
			} `json:"from"`
		} `json:"messages"`
	}
	if err := read(&inbox, "inbox", mailbox); err != nil {
		return nil, err
	}
	answers := make([]agentsessions.Answer, len(inbox.Messages))
	for index, message := range inbox.Messages {
		address := message.From.Mailbox
		if address != "" && message.From.Device != "" {
			address += "@" + message.From.Device
		}
		answers[index] = agentsessions.Answer{
			ID: message.ID, SessionID: message.From.Session, Mailbox: address, From: message.From.Description, Text: message.Text, At: message.SentAt,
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
