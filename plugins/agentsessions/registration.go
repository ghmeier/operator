package agentsessions

import (
	"fmt"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

type ToolServerRegistration struct {
	Title       string
	DisplayName string
	Address     string
	Get         []string
	Add         []string
	Replace     [][]string
	// OutOfReach returns the fix in words when Replace cannot change the server that Get shows.
	OutOfReach func(shown string) string
}

func (registration ToolServerRegistration) Check() plugin.Check {
	return plugin.Check{Title: registration.Title, Run: registration.findings}
}

func (registration ToolServerRegistration) findings() []plugin.Finding {
	if _, err := shell.LookPath(registration.Get[0]); err != nil {
		return nil
	}
	name, address := registration.DisplayName, registration.Address
	output, err := shell.Run(registration.Get...)
	switch {
	case err != nil:
		return []plugin.Finding{{
			Severity:    plugin.Warning,
			Text:        fmt.Sprintf("%s has no MCP server named opr, so your own %s sessions cannot read the boards.", name, name),
			FixCommands: [][]string{registration.Add},
		}}
	// The output layout is the program's to change, so the address is searched for, not parsed.
	case !strings.Contains(string(output), address):
		finding := plugin.Finding{
			Severity:    plugin.Warning,
			Text:        fmt.Sprintf("%s's MCP server named opr is not at %s, so your own %s sessions cannot read the boards.", name, address, name),
			FixCommands: registration.Replace,
		}
		if registration.OutOfReach != nil {
			if fix := registration.OutOfReach(string(output)); fix != "" {
				finding.Fix, finding.FixCommands = fix, nil
			}
		}
		return []plugin.Finding{finding}
	}
	return []plugin.Finding{{Severity: plugin.Passed, Text: fmt.Sprintf("%s has an MCP server named opr at %s.", name, address)}}
}
