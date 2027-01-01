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
		Purpose:        "lists and messages your sessions, also those on your other devices",
		Install:        "brew install --cask ghmeier/tap/ase, or download it from https://github.com/ghmeier/agent-session/releases",
		InstallCommand: []string{"brew", "install", "--cask", "ghmeier/tap/ase"},
		Update:         "brew upgrade --cask ghmeier/tap/ase, or the way you installed it",
		CheckCommand:   []string{program, "setup", "--check"},
		SetupCommand:   []string{program, "setup"},
		UnknownCommand: `there is no command "setup"`,
		NeedsOneOf:     []string{"claude", "codex", "pi", "agy"},
	}}
}

func (exchange) Available() bool {
	_, err := shell.LookPath(program)
	return err == nil
}

type listedSession struct {
	ID           string                               `json:"id"`
	Name         string                               `json:"name"`
	Agent        string                               `json:"agent"`
	Directory    string                               `json:"directory"`
	Repository   string                               `json:"repository"`
	Branch       string                               `json:"branch"`
	Status       string                               `json:"status"`
	WaitingFor   string                               `json:"waiting_for"`
	LastActive   time.Time                            `json:"last_active"`
	PullRequests []agentsessions.PullRequestReference `json:"pull_requests"`
	WorksOn      []agentsessions.PullRequestReference `json:"works_on"`
	Documents    []agentsessions.DocumentReference    `json:"documents"`
	Claims       []agentsessions.BranchReference      `json:"claimed_branches"`
	LastReply    struct {
		Text string    `json:"text"`
		At   time.Time `json:"at"`
	} `json:"last_reply"`
	UsageLimit *struct {
		ResetsAt time.Time `json:"resets_at"`
	} `json:"usage_limit"`
}

func list() ([]listedSession, error) {
	var listed struct {
		Sessions []listedSession `json:"sessions"`
	}
	err := read(&listed, "who", "--json")
	return listed.Sessions, err
}

func (listed listedSession) session() agentsessions.Session {
	session := agentsessions.Session{
		ID: listed.ID, Name: listed.Name, Repository: listed.Repository, Branch: listed.Branch, Directory: listed.Directory,
		Status: statusOf(listed.Status), WaitingFor: listed.WaitingFor, LastActive: listed.LastActive, LastReply: agentsessions.Reply(listed.LastReply),
		PullRequests: listed.PullRequests, WorksOn: listed.WorksOn, Documents: listed.Documents, ClaimedBranches: listed.Claims,
	}
	if listed.UsageLimit != nil {
		session.Limited, session.LimitedUntil = true, listed.UsageLimit.ResetsAt
	}
	return session
}

func (exchange) Sessions() ([]agentsessions.Session, error) {
	listed, err := list()
	if err != nil {
		return nil, err
	}
	sessions := make([]agentsessions.Session, len(listed))
	for index, entry := range listed {
		sessions[index] = entry.session()
		if entry.Directory == "" {
			sessions[index].WorksOn = entry.PullRequests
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

func (exchange) Questions(sessionID string) ([]agentsessions.Question, error) {
	var inbox struct {
		Messages []struct {
			agentsessions.Question
			From struct {
				Session string `json:"session"`
			} `json:"from"`
		} `json:"messages"`
	}
	if err := read(&inbox, "inbox", "--json"); err != nil {
		return nil, err
	}
	var questions []agentsessions.Question
	for _, message := range inbox.Messages {
		if message.From.Session == sessionID {
			questions = append(questions, message.Question)
		}
	}
	return questions, nil
}

func (exchange) Answer(question agentsessions.Question, text string) error {
	_, err := shell.RunWithInput(text, program, "send", question.Address)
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
