package claude

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

const toolServerURL = "http://127.0.0.1:7341/mcp"

func stubClaude(t *testing.T, installed bool, registration *string) *[][]string {
	t.Helper()
	originalRun, originalLookPath := shell.Run, shell.LookPath
	t.Cleanup(func() { shell.Run, shell.LookPath = originalRun, originalLookPath })
	shell.LookPath = func(program string) (string, error) {
		if !installed {
			return "", errors.New("not found")
		}
		return "/bin/" + program, nil
	}
	commands := &[][]string{}
	shell.Run = func(arguments ...string) ([]byte, error) {
		*commands = append(*commands, arguments)
		if registration == nil {
			return nil, errors.New("No MCP server found with name: opr.")
		}
		return []byte(*registration), nil
	}
	return commands
}

func runChecks(provider provider) []plugin.Finding {
	var findings []plugin.Finding
	for _, check := range provider.Checks() {
		findings = append(findings, check.Run()...)
	}
	return findings
}

func registrationAt(url string) *string {
	registration := "opr:\n  Scope: User config (available in all your projects)\n  Status: Connected\n  Type: http\n  URL: " + url + "\n"
	return &registration
}

func TestChecksReportClaudeMissingFromThePathAsAProblemWithoutAskingClaudeCode(t *testing.T) {
	commands := stubClaude(t, false, nil)

	findings := runChecks(provider{toolServerURL: toolServerURL})

	if len(findings) != 1 || findings[0].Severity != plugin.Problem || findings[0].Fix == "" || len(*commands) != 0 {
		t.Fatalf("findings = %+v, commands = %v", findings, *commands)
	}
}

func TestChecksWarnWithTheCommandsThatRegisterTheToolAddressWithClaudeCode(t *testing.T) {
	add := []string{"claude", "mcp", "add", "--transport", "http", "--scope", "user", "opr", toolServerURL}
	cases := map[string]struct {
		registration *string
		expected     [][]string
	}{
		"no server named opr": {expected: [][]string{add}},
		"another address": {
			registration: registrationAt("http://127.0.0.1:9999/mcp"),
			expected:     [][]string{{"claude", "mcp", "remove", "opr", "--scope", "user"}, add},
		},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			commands := stubClaude(t, true, test.registration)

			findings := runChecks(provider{toolServerURL: toolServerURL})

			last := findings[len(findings)-1]
			if last.Severity != plugin.Warning || !reflect.DeepEqual(last.FixCommands, test.expected) {
				t.Fatalf("findings = %+v, expected the fix %v", findings, test.expected)
			}
			if expected := []string{"claude", "mcp", "get", "opr"}; !slices.Equal((*commands)[0], expected) {
				t.Fatalf("command = %v, expected %v", (*commands)[0], expected)
			}
		})
	}
}

func TestChecksOfferNoCommandWhenAServerOfThisDirectoryHidesTheUsersOwn(t *testing.T) {
	for _, scope := range []string{"Local config (private to you in this project)", "Project config (shared via .mcp.json)"} {
		t.Run(scope, func(t *testing.T) {
			registration := "opr:\n  Scope: " + scope + "\n  Type: http\n  URL: http://127.0.0.1:9999/mcp\n"
			stubClaude(t, true, &registration)

			findings := runChecks(provider{toolServerURL: toolServerURL})

			last := findings[len(findings)-1]
			if last.Severity != plugin.Warning || len(last.FixCommands) != 0 || !strings.Contains(last.Fix, "claude mcp get opr") {
				t.Fatalf("findings = %+v", findings)
			}
		})
	}
}

func TestChecksPassWhenTheServerNamedPrsIsAtTheToolAddress(t *testing.T) {
	stubClaude(t, true, registrationAt(toolServerURL))

	findings := runChecks(provider{toolServerURL: toolServerURL})

	for _, finding := range findings {
		if finding.Severity != plugin.Passed {
			t.Fatalf("findings = %+v, expected every one to pass", findings)
		}
	}
}

func TestChecksDoNotAskClaudeCodeForServersWhenPrsServesNoTools(t *testing.T) {
	commands := stubClaude(t, true, nil)

	findings := runChecks(provider{})

	if len(findings) != 1 || findings[0].Severity != plugin.Passed || len(*commands) != 0 {
		t.Fatalf("findings = %+v, commands = %v", findings, *commands)
	}
}

func TestAdviceSuggestsTheSessionsPluginWhenClaudeIsOnThePathAndNothingWhenItIsNot(t *testing.T) {
	stubClaude(t, true, nil)
	found := suggestAgentSessions()
	stubClaude(t, false, nil)
	missing := suggestAgentSessions()

	if len(found) != 1 || found[0].Severity != plugin.Suggestion || !strings.Contains(found[0].Fix, "agent_sessions") {
		t.Fatalf("with claude: %+v", found)
	}
	if len(missing) != 0 {
		t.Fatalf("without claude: %+v", missing)
	}
}

func TestProviderIsAvailableOnlyWhenClaudeIsOnThePath(t *testing.T) {
	stubClaude(t, true, nil)
	installed := provider{}.Available()
	stubClaude(t, false, nil)
	missing := provider{}.Available()

	if !installed || missing {
		t.Fatalf("available with claude installed = %v, without = %v", installed, missing)
	}
}
