package codex

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

const toolServerURL = "http://127.0.0.1:7341/mcp"

func TestChecksWarnWithTheCommandThatRegistersTheToolAddressWithCodex(t *testing.T) {
	add := []string{"codex", "mcp", "add", "opr", "--url", toolServerURL}
	cases := map[string]struct {
		output  string
		failure error
	}{
		"no server named opr": {failure: errors.New("Error: No MCP server named 'opr' found.")},
		"another address":     {output: "opr\n  enabled: true\n  transport: streamable_http\n  url: http://127.0.0.1:9999/mcp\n"},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			originalRun, originalLookPath := shell.Run, shell.LookPath
			t.Cleanup(func() { shell.Run, shell.LookPath = originalRun, originalLookPath })
			shell.LookPath = func(program string) (string, error) { return "/bin/" + program, nil }
			var commands [][]string
			shell.Run = func(arguments ...string) ([]byte, error) {
				commands = append(commands, arguments)
				return []byte(test.output), test.failure
			}

			var findings []plugin.Finding
			for _, check := range (provider{toolServerURL: toolServerURL}).Checks() {
				findings = append(findings, check.Run()...)
			}

			last := findings[len(findings)-1]
			if last.Severity != plugin.Warning || !reflect.DeepEqual(last.FixCommands, [][]string{add}) {
				t.Fatalf("findings = %+v", findings)
			}
			if expected := [][]string{{"codex", "mcp", "get", "opr"}}; !slices.EqualFunc(commands, expected, slices.Equal) {
				t.Fatalf("commands = %v, expected %v", commands, expected)
			}
		})
	}
}
