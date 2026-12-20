package codex

import "github.com/ghmeier/operator/internal/plugin"

func (*provider) Checks() []plugin.Check {
	return []plugin.Check{{Title: "codex", Run: func() []plugin.Finding {
		return []plugin.Finding{plugin.ProgramFinding("codex", plugin.Finding{
			Severity: plugin.Problem,
			Text:     "codex is not on the PATH, so the operator agent cannot wake an agent.",
			Fix:      "Install the Codex CLI and make sure the codex command is on the PATH, or remove \"operator\" from plugins.",
		})}
	}}}
}
