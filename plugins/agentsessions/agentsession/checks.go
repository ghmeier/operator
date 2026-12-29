package agentsession

import (
	"github.com/ghmeier/operator/internal/plugin"
)

func (exchange exchange) Checks() []plugin.Check {
	return []plugin.Check{{Title: program, Run: func() []plugin.Finding {
		finding := plugin.ProgramFinding(program, plugin.Finding{
			Severity: plugin.Warning,
			Text:     "ase is not on the PATH, so your Claude Code and Codex sessions do not show.",
			Fix:      "Install agent-session from https://github.com/ghmeier/agent-session, along with its Claude Code or Codex plugin.",
		})
		if finding.Severity != plugin.Passed {
			return []plugin.Finding{finding}
		}
		return []plugin.Finding{finding, exchange.listFinding()}
	}}}
}

func (exchange exchange) listFinding() plugin.Finding {
	if _, err := exchange.Sessions(); err != nil {
		return plugin.Finding{
			Severity: plugin.Warning,
			Text:     "ase cannot list sessions, so your Claude Code and Codex sessions do not show: " + err.Error(),
			Fix:      "Run that command yourself to see the failure, and upgrade ase if it is out of date.",
		}
	}
	return plugin.Finding{Severity: plugin.Passed, Text: "ase can list sessions."}
}
