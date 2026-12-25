package claude

import (
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentsessions"
)

func init() {
	agentsessions.RegisterAdvice(suggestAgentSessions)
}

func (provider) Available() bool {
	_, err := shell.LookPath("claude")
	return err == nil
}

func (provider provider) Checks() []plugin.Check {
	checks := []plugin.Check{{Title: "claude", Run: func() []plugin.Finding {
		return []plugin.Finding{plugin.ProgramFinding("claude", plugin.Finding{
			Severity: plugin.Problem,
			Text:     "claude is not on the PATH, so agent_sessions cannot list sessions or send messages.",
			Fix:      "Install Claude Code and make sure the claude command is on the PATH, or remove \"agent_sessions\" from plugins.",
		})}
	}}}
	if provider.toolServerURL != "" {
		checks = append(checks, registration(provider.toolServerURL).Check())
	}
	return checks
}

func registration(url string) agentsessions.ToolServerRegistration {
	add := []string{"claude", "mcp", "add", "--transport", "http", "--scope", "user", "opr", url}
	return agentsessions.ToolServerRegistration{
		Title:       "claude mcp opr",
		DisplayName: "Claude Code",
		Address:     url,
		Get:         []string{"claude", "mcp", "get", "opr"},
		Add:         add,
		// claude mcp add refuses a name that is already registered.
		Replace:    [][]string{{"claude", "mcp", "remove", "opr", "--scope", "user"}, add},
		OutOfReach: hiddenByThisDirectory,
	}
}

// Claude Code shows a server registered for one directory in place of the user's server of the same name.
func hiddenByThisDirectory(shown string) string {
	if strings.Contains(shown, "Scope: User config") {
		return ""
	}
	return "This directory has its own server named opr, which hides the one for all your projects. Run claude mcp get opr to see how to remove it, then run opr --setup again."
}

func suggestAgentSessions() []plugin.Finding {
	if _, err := shell.LookPath("claude"); err != nil {
		return nil
	}
	return []plugin.Finding{{
		Severity: plugin.Suggestion,
		Text:     "claude is on the PATH, so the agent_sessions plugin could show the Claude Code session working on each pull request and message it.",
		Fix:      "Add \"agent_sessions\" to plugins.",
	}}
}
