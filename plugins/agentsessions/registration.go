package agentsessions

import (
	"fmt"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

type ToolServerRegistration struct {
	Program     string
	DisplayName string
	Address     string
	Add         []string
	Replace     [][]string
}

func (registration ToolServerRegistration) Check() plugin.Check {
	return plugin.Check{Title: registration.Program + " mcp opr", Run: registration.findings}
}

func (registration ToolServerRegistration) findings() []plugin.Finding {
	if _, err := shell.LookPath(registration.Program); err != nil {
		return nil
	}
	name, address := registration.DisplayName, registration.Address
	output, err := shell.Run(registration.Program, "mcp", "get", "opr")
	switch {
	case err != nil:
		return []plugin.Finding{{
			Severity:    plugin.Warning,
			Text:        fmt.Sprintf("%s has no MCP server named opr, so your own %s sessions cannot read the boards.", name, name),
			FixCommands: [][]string{registration.Add},
		}}
	// The output layout is the program's to change, so the address is searched for, not parsed.
	case !strings.Contains(string(output), address):
		return []plugin.Finding{{
			Severity:    plugin.Warning,
			Text:        fmt.Sprintf("%s's MCP server named opr is not at %s, so your own %s sessions cannot read the boards.", name, address, name),
			FixCommands: registration.Replace,
		}}
	}
	return []plugin.Finding{{Severity: plugin.Passed, Text: fmt.Sprintf("%s has an MCP server named opr at %s.", name, address)}}
}
