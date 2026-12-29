package claude

import (
	"github.com/ghmeier/operator/plugins/agentsessions"
	"github.com/ghmeier/operator/plugins/agentsessions/agentsession"
)

const program = "claude"

func init() {
	agentsessions.RegisterProvider(program, func(settings agentsessions.ProviderSettings) (agentsessions.Provider, error) {
		return provider{Agent: agentsession.Agent(program), toolServerURL: settings.ToolServerURL}, nil
	})
}

type provider struct {
	agentsession.Agent
	toolServerURL string
}

func (provider) StartCommand(name, prompt string) []string {
	return []string{program, "--name", name, "--", prompt}
}
