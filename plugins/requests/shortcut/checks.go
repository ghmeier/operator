package shortcut

import (
	"fmt"

	"github.com/ghmeier/operator/internal/plugin"
)

func (provider *provider) Checks() []plugin.Check {
	return []plugin.Check{{Title: "[shortcut] access", Run: checkAccess}}
}

func checkAccess() []plugin.Finding {
	program := plugin.ProgramFinding("short", plugin.Finding{
		Severity: plugin.Problem,
		Text:     "short is not on the PATH, so no Shortcut stories can load.",
		Fix:      "Run: " + installProgram + ", then: short install",
	})
	if program.Severity != plugin.Passed {
		return []plugin.Finding{program}
	}
	if _, err := stateNames(); err != nil {
		return []plugin.Finding{program, {
			Severity: plugin.Problem,
			Text:     fmt.Sprintf("short cannot read your Shortcut workspace: %v.", err),
			Fix:      "Run: short install",
		}}
	}
	return []plugin.Finding{program, {Severity: plugin.Passed, Text: "short can read your Shortcut workspace."}}
}
