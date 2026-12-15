package claude

import (
	"errors"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

func withClaudeOnThePath(t *testing.T, installed bool) {
	t.Helper()
	original := shell.LookPath
	t.Cleanup(func() { shell.LookPath = original })
	shell.LookPath = func(program string) (string, error) {
		if !installed {
			return "", errors.New("not found")
		}
		return "/bin/" + program, nil
	}
}

func runChecks(provider *provider) []plugin.Finding {
	var findings []plugin.Finding
	for _, check := range provider.Checks() {
		findings = append(findings, check.Run()...)
	}
	return findings
}

func TestChecksReportClaudeMissingFromThePathAsAProblemWithAFixAndPassWhenItIsThere(t *testing.T) {
	withClaudeOnThePath(t, false)
	missing := runChecks(newProvider())
	withClaudeOnThePath(t, true)
	found := runChecks(newProvider())

	if len(missing) != 1 || missing[0].Severity != plugin.Problem || missing[0].Fix == "" {
		t.Fatalf("without claude: %+v", missing)
	}
	if len(found) != 1 || found[0].Severity != plugin.Passed {
		t.Fatalf("with claude: %+v", found)
	}
}

func TestAdviceSuggestsTheOperatorWhenClaudeIsOnThePathAndNothingWhenItIsNot(t *testing.T) {
	withClaudeOnThePath(t, true)
	found := suggestOperator()
	withClaudeOnThePath(t, false)
	missing := suggestOperator()

	if len(found) != 1 || found[0].Severity != plugin.Suggestion || !strings.Contains(found[0].Fix, "[mcp] address") {
		t.Fatalf("with claude: %+v", found)
	}
	if len(missing) != 0 {
		t.Fatalf("without claude: %+v", missing)
	}
}
