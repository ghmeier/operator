package agentsession

import (
	"errors"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentsessions"
)

type Agent string

var (
	errNotInstalled = errors.New("ase is not installed, and Claude Code and Codex sessions are listed through it; run opr --setup")
	errTooOld       = errors.New("ase is too old to list Claude Code and Codex sessions; upgrade it, for example with brew upgrade --cask ghmeier/tap/ase")
)

func (agent Agent) Available() bool {
	_, err := shell.LookPath(string(agent))
	return err == nil
}

func (agent Agent) Sessions() ([]agentsessions.Session, error) {
	if !(exchange{}).Available() {
		return nil, errNotInstalled
	}
	listed, err := list()
	if err != nil {
		return nil, err
	}
	var sessions []agentsessions.Session
	for _, entry := range listed {
		if entry.Agent == "" {
			return nil, errTooOld
		}
		// ase leaves out the directory of a session on another device.
		if entry.Agent == string(agent) && entry.Directory != "" {
			sessions = append(sessions, entry.session())
		}
	}
	return sessions, nil
}

func (Agent) Send(session agentsessions.Session, message string) error {
	return exchange{}.Send(session.ID, message)
}
