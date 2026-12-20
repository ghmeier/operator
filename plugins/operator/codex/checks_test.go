package codex

import (
	"errors"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

func withCodexOnThePath(t *testing.T, installed bool) {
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

func TestChecksReportCodexMissingFromThePathAsAProblemWithAFixAndPassWhenItIsThere(t *testing.T) {
	withCodexOnThePath(t, false)
	missing := runChecks(newProvider(t))
	withCodexOnThePath(t, true)
	found := runChecks(newProvider(t))

	if len(missing) != 1 || missing[0].Severity != plugin.Problem || missing[0].Fix == "" {
		t.Fatalf("without codex: %+v", missing)
	}
	if len(found) != 1 || found[0].Severity != plugin.Passed {
		t.Fatalf("with codex: %+v", found)
	}
}
