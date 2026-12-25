package codex

import (
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/agentsessions"
)

func (provider provider) Checks() []plugin.Check {
	checks := []plugin.Check{{Title: "codex", Run: func() []plugin.Finding {
		return []plugin.Finding{plugin.ProgramFinding("codex", plugin.Finding{
			Severity: plugin.Problem,
			Text:     "codex is not on the PATH, so agent_sessions cannot send messages to Codex sessions.",
			Fix:      "Install the Codex CLI and make sure the codex command is on the PATH, or take \"codex\" out of [agent_sessions] providers.",
		})}
	}}}
	if provider.toolServerURL != "" {
		checks = append(checks, registration(provider.toolServerURL).Check())
	}
	return checks
}

func registration(url string) agentsessions.ToolServerRegistration {
	// codex mcp add overwrites a server of the same name, so adding also replaces.
	add := []string{"codex", "mcp", "add", "opr", "--url", url}
	return agentsessions.ToolServerRegistration{
		Title:       "codex mcp opr",
		DisplayName: "Codex",
		Address:     url,
		Get:         []string{"codex", "mcp", "get", "opr"},
		Add:         add,
		Replace:     [][]string{add},
	}
}
