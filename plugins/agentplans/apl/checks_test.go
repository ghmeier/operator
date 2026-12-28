package apl

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/setupprogramtest"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentplans"
)

func stubApl(t *testing.T, installed bool, version string, versionError error) {
	t.Helper()
	originalRun, originalLookPath := shell.Run, shell.LookPath
	t.Cleanup(func() { shell.Run, shell.LookPath = originalRun, originalLookPath })
	shell.LookPath = func(program string) (string, error) {
		if !installed {
			return "", errors.New("not found")
		}
		return "/bin/" + program, nil
	}
	shell.Run = func(arguments ...string) ([]byte, error) {
		if strings.Join(arguments, " ") != "apl --version" {
			return nil, errors.New("unexpected command " + strings.Join(arguments, " "))
		}
		return []byte(version + "\n"), versionError
	}
}

func runAplChecks() []plugin.Finding {
	var findings []plugin.Finding
	for _, check := range aplChecks() {
		findings = append(findings, check.Run()...)
	}
	return findings
}

func TestChecksReportAplMissingFromThePathAsAProblem(t *testing.T) {
	stubApl(t, false, "", nil)

	findings := runAplChecks()

	if len(findings) != 1 || findings[0].Severity != plugin.Problem || findings[0].Fix == "" {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestChecksWarnWhenAplIsOlderThanTheStatusCommandNeeds(t *testing.T) {
	stubApl(t, true, "0.8.3", nil)

	findings := runAplChecks()

	last := findings[len(findings)-1]
	if last.Severity != plugin.Warning || !strings.Contains(last.Text, "0.8.3") || !strings.Contains(last.Fix, minimumNotesVersion.String()) {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestChecksWarnThatNotesAreNotShownForAplBetweenTheStatusAndNotesVersions(t *testing.T) {
	stubApl(t, true, "0.10.4", nil)

	findings := runAplChecks()

	last := findings[len(findings)-1]
	if last.Severity != plugin.Warning || !strings.Contains(last.Text, "notes") || !strings.Contains(last.Fix, minimumNotesVersion.String()) {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestChecksPassForAplThatShowsNotes(t *testing.T) {
	stubApl(t, true, "0.11.0", nil)

	for _, finding := range runAplChecks() {
		if finding.Severity != plugin.Passed {
			t.Fatalf("finding = %+v", finding)
		}
	}
}

func TestChecksPassForAVersionThatComparesAboveTheMinimumByNumberAndNotByText(t *testing.T) {
	stubApl(t, true, "apl 0.12.0", nil)

	findings := runAplChecks()

	for _, finding := range findings {
		if finding.Severity != plugin.Passed {
			t.Fatalf("findings = %+v", findings)
		}
	}
}

func TestChecksWarnInsteadOfFailingWhenTheVersionCannotBeRead(t *testing.T) {
	for name, stub := range map[string]func(*testing.T){
		"unparseable": func(t *testing.T) { stubApl(t, true, "unknown build", nil) },
		"failing":     func(t *testing.T) { stubApl(t, true, "", errors.New("unknown option '--version'")) },
	} {
		t.Run(name, func(t *testing.T) {
			stub(t)

			findings := runAplChecks()

			last := findings[len(findings)-1]
			if last.Severity != plugin.Warning {
				t.Errorf("findings = %+v", findings)
			}
		})
	}
}

func TestExternalDocumentsUseNoProgramToSetUp(t *testing.T) {
	documents, err := newExternal(agentplans.DocumentsSettings{Command: []string{"plans"}})
	if err != nil {
		t.Fatal(err)
	}

	programs := documents.(plugin.UsingPrograms).SetupPrograms()

	if len(programs) != 0 {
		t.Fatalf("programs = %+v", programs)
	}
}

func TestSetupRunsAplSetupCommandsAndRecognizesAnAplTooOldForThem(t *testing.T) {
	originalLookPath, originalCombined, originalAttached := shell.LookPath, shell.RunCombined, shell.RunAttached
	t.Cleanup(func() {
		shell.LookPath, shell.RunCombined, shell.RunAttached = originalLookPath, originalCombined, originalAttached
	})
	shell.LookPath = func(program string) (string, error) { return "/bin/" + program, nil }
	var runs []string
	shell.RunAttached = func(_ io.Reader, _, _ io.Writer, arguments ...string) error {
		runs = append(runs, strings.Join(arguments, " "))
		return nil
	}
	answers := []struct {
		output string
		err    error
		asked  []string
	}{
		{"a step is missing", &exec.ExitError{}, []string{"Run apl setup now?"}},
		{`error: unknown command 'setup'`, &exec.ExitError{}, nil},
	}
	var output strings.Builder
	documents, err := newApl(agentplans.DocumentsSettings{})
	if err != nil {
		t.Fatal(err)
	}
	programs := documents.(plugin.UsingPrograms).SetupPrograms()

	for _, answer := range answers {
		shell.RunCombined = func(_ context.Context, arguments ...string) ([]byte, error) {
			runs = append(runs, strings.Join(arguments, " "))
			return []byte(answer.output), answer.err
		}
		output.WriteString(setupprogramtest.Run(t, programs, answer.asked...))
	}

	expected := []string{"apl setup --check", "apl setup", "apl setup --check"}
	if !slices.Equal(runs, expected) || !strings.Contains(output.String(), "too old") {
		t.Fatalf("ran %q, expected %q, printed %q", runs, expected, output.String())
	}
}
