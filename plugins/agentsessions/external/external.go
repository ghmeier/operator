package external

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentsessions"
)

func init() {
	agentsessions.RegisterProvider("external", newProvider)
}

func newProvider(settings agentsessions.ProviderSettings) (agentsessions.Provider, error) {
	return &provider{command: settings.Command, now: time.Now}, nil
}

const listingLifetime = 5 * time.Second

type provider struct {
	command []string
	now     func() time.Time

	mutex    sync.Mutex
	sessions []agentsessions.Session
	listedAt time.Time
}

type listing struct {
	Sessions []struct {
		ID           string                               `json:"id"`
		Name         string                               `json:"name"`
		Repository   string                               `json:"repository"`
		Branch       string                               `json:"branch"`
		Status       string                               `json:"status"`
		LastActive   time.Time                            `json:"last_active"`
		PullRequests []agentsessions.PullRequestReference `json:"pull_requests"`
		Documents    []agentsessions.DocumentReference    `json:"documents"`
		URL          string                               `json:"url"`
		LastReply    struct {
			Text string    `json:"text"`
			At   time.Time `json:"at"`
		} `json:"last_reply"`
	} `json:"sessions"`
}

func (provider *provider) Available() bool { return len(provider.command) > 0 }

func (provider *provider) Validate() error {
	if !provider.Available() {
		return errors.New(`[agent_sessions] providers names "external", which needs command, the program that lists sessions and sends messages`)
	}
	return nil
}

func (provider *provider) Sessions() ([]agentsessions.Session, error) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	if !provider.listedAt.IsZero() && provider.now().Sub(provider.listedAt) < listingLifetime {
		return slices.Clone(provider.sessions), nil
	}
	sessions, err := provider.list()
	if err != nil {
		return nil, err
	}
	provider.sessions, provider.listedAt = sessions, provider.now()
	return slices.Clone(sessions), nil
}

func (provider *provider) list() ([]agentsessions.Session, error) {
	output, err := shell.Run(provider.with("list")...)
	if err != nil {
		return nil, fmt.Errorf("listing sessions: %w", err)
	}
	var listed listing
	if err := json.Unmarshal(output, &listed); err != nil {
		return nil, fmt.Errorf("reading the sessions that %s listed: %w", provider.command[0], err)
	}
	sessions := make([]agentsessions.Session, len(listed.Sessions))
	for index, entry := range listed.Sessions {
		if entry.ID == "" {
			return nil, fmt.Errorf("session %d that %s listed has no id", index+1, provider.command[0])
		}
		if entry.URL != "" && !strings.HasPrefix(entry.URL, "https://") && !strings.HasPrefix(entry.URL, "http://") {
			return nil, fmt.Errorf("session %s that %s listed has a url that is not a web address: %s", entry.ID, provider.command[0], entry.URL)
		}
		sessions[index] = agentsessions.Session{
			ID: entry.ID, Name: cmp.Or(entry.Name, entry.ID), Repository: entry.Repository, Branch: entry.Branch,
			Status: statusOf(entry.Status), LastActive: entry.LastActive,
			PullRequests: entry.PullRequests, Documents: entry.Documents,
			URL: entry.URL, LastReply: agentsessions.Reply{Text: entry.LastReply.Text, At: entry.LastReply.At},
		}
	}
	return sessions, nil
}

func statusOf(name string) agentsessions.Status {
	switch status := agentsessions.Status(name); status {
	case agentsessions.StatusIdle, agentsessions.StatusBusy, agentsessions.StatusBlocked:
		return status
	}
	return agentsessions.StatusUnknown
}

func (provider *provider) Send(session agentsessions.Session, message string) error {
	_, err := shell.RunWithInput(message, provider.with("send", session.ID)...)
	return err
}

func (provider *provider) StartCommand(name, prompt string) []string {
	return provider.with("start", name, prompt)
}

func (provider *provider) with(arguments ...string) []string {
	return append(slices.Clone(provider.command), arguments...)
}

// Sessions can run on other machines, where the tool server's local address leads nowhere.
func (provider *provider) ReachesToolServer() bool { return false }

func (provider *provider) Checks() []plugin.Check {
	const setting = "[agent_sessions] command"
	return []plugin.Check{{Title: setting, Run: func() []plugin.Finding {
		return []plugin.Finding{plugin.ExecutableFinding(setting, provider.command[0])}
	}}}
}
