package claude

import (
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/operator"
)

func init() {
	operator.RegisterAdvice(suggestOperator)
}

func (*provider) Checks() []plugin.Check {
	return []plugin.Check{{Title: "claude", Run: func() []plugin.Finding {
		return []plugin.Finding{plugin.ProgramFinding("claude", plugin.Finding{
			Severity: plugin.Problem,
			Text:     "claude is not on the PATH, so the operator agent cannot wake an agent.",
			Fix:      "Install Claude Code and make sure the claude command is on the PATH, or remove \"operator\" from plugins.",
		})}
	}}}
}

func suggestOperator() []plugin.Finding {
	if _, err := shell.LookPath("claude"); err != nil {
		return nil
	}
	return []plugin.Finding{{
		Severity: plugin.Suggestion,
		Text:     "claude is on the PATH, so the operator plugin could wake an agent on board events.",
		Fix:      "Add \"operator\" to plugins. It needs [mcp] address to be set.",
	}}
}
