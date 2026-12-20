package codex

import "github.com/ghmeier/operator/internal/plugin"

func (provider) Checks() []plugin.Check {
	return []plugin.Check{{Title: "codex", Run: func() []plugin.Finding {
		return []plugin.Finding{plugin.ProgramFinding("codex", plugin.Finding{
			Severity: plugin.Problem,
			Text:     "codex is not on the PATH, so agent_sessions cannot send messages to Codex sessions.",
			Fix:      "Install the Codex CLI and make sure the codex command is on the PATH, or take \"codex\" out of [agent_sessions] providers.",
		})}
	}}}
}
