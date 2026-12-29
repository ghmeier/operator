package codex

import (
	"github.com/ghmeier/operator/plugins/agentsessions"
	"github.com/ghmeier/operator/plugins/agentsessions/agentsession"
)

const program = "codex"

func init() {
	agentsessions.RegisterProvider(program, func(settings agentsessions.ProviderSettings) (agentsessions.Provider, error) {
		return provider{Agent: agentsession.Agent(program), toolServerURL: settings.ToolServerURL}, nil
	})
}

type provider struct {
	agentsession.Agent
	toolServerURL string
}

func (provider) QueuesMessages() bool { return true }

func (provider) StartCommand(_, prompt string) []string {
	return []string{program, prompt}
}
