package portable

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

// Inspect just the user-level entry. Running "mcp list" can launch unrelated servers.
func serverCheck(program, url string) plugin.Check {
	return plugin.Check{Title: program + " MCP", Run: func() []plugin.Finding {
		if _, err := shell.LookPath(program); err != nil {
			return nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return []plugin.Finding{{Severity: plugin.Warning, Text: err.Error()}}
		}
		path := filepath.Join(home, ".gemini/config/mcp_config.json")
		add := []string{"agy", "mcp", "add", "--type", "http", "opr", url}
		if program == "pi" {
			dir := os.Getenv("PI_CODING_AGENT_DIR")
			if dir == "" {
				dir = filepath.Join(home, ".pi/agent")
			}
			path = filepath.Join(dir, "mcp.json")
			add = []string{"pi", "mcp", "add", "opr", "--url", url, "--exposure", "direct"}
		}
		return []plugin.Finding{inspectServer(path, url, add)}
	}}
}

func inspectServer(path, url string, add []string) plugin.Finding {
	var config struct {
		Servers map[string]struct {
			URL, ServerURL, Exposure string
			Disabled                 bool
			Enabled                  *bool
		} `json:"mcpServers"`
	}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &config)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return plugin.Finding{Severity: plugin.Warning, Text: "Cannot check opr in " + path + ": " + err.Error()}
	}
	entry, exists := config.Servers["opr"]
	if !exists {
		return plugin.Finding{Severity: plugin.Warning, Text: "No opr MCP server in " + path + ".", FixCommands: [][]string{add}}
	}
	if (entry.URL != url && entry.ServerURL != url) || entry.Disabled || (entry.Enabled != nil && !*entry.Enabled) || (add[0] == "pi" && entry.Exposure != "direct") {
		return plugin.Finding{Severity: plugin.Warning, Text: "Check the opr MCP server in " + path + ".", Fix: "Enable opr at " + url + " and use direct exposure in Pi."}
	}
	return plugin.Finding{Severity: plugin.Passed, Text: "Found the opr MCP server at " + url + "."}
}
