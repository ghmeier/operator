package agentsession

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/setupprogramtest"
	"github.com/ghmeier/operator/internal/shell"
)

func TestChecksReportWhetherAseIsInstalledAndCanListSessions(t *testing.T) {
	list := [][]string{{"ase", "who", "--json"}}
	tests := []struct {
		name       string
		installed  bool
		listError  error
		severities []plugin.Severity
		runs       [][]string
	}{
		{"missing", false, nil, []plugin.Severity{plugin.Warning}, nil},
		{"working", true, nil, []plugin.Severity{plugin.Passed, plugin.Passed}, list},
		{"failing", true, errors.New("the node is broken"), []plugin.Severity{plugin.Passed, plugin.Warning}, list},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runs := programPrints(t, `{"sessions": []}`)
			printing := shell.Run
			shell.Run = func(arguments ...string) ([]byte, error) {
				output, _ := printing(arguments...)
				return output, test.listError
			}
			originalLookPath := shell.LookPath
			t.Cleanup(func() { shell.LookPath = originalLookPath })
			shell.LookPath = func(program string) (string, error) {
				if !test.installed {
					return "", errors.New("not found")
				}
				return "/bin/" + program, nil
			}

			var severities []plugin.Severity
			for _, check := range (exchange{}).Checks() {
				for _, finding := range check.Run() {
					severities = append(severities, finding.Severity)
				}
			}

			if !reflect.DeepEqual(severities, test.severities) || !reflect.DeepEqual(*runs, test.runs) {
				t.Fatalf("severities = %v, ran %q", severities, *runs)
			}
		})
	}
}

func TestSetupRunsAseSetupCommandsAndRecognizesAnAseTooOldForThem(t *testing.T) {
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
		{"a step is missing", &exec.ExitError{}, []string{"Run ase setup now?"}},
		{`ase: there is no command "setup"; run ase help`, &exec.ExitError{}, nil},
	}
	var output strings.Builder

	for _, answer := range answers {
		shell.RunCombined = func(_ context.Context, arguments ...string) ([]byte, error) {
			runs = append(runs, strings.Join(arguments, " "))
			return []byte(answer.output), answer.err
		}
		output.WriteString(setupprogramtest.Run(t, exchange{}.SetupPrograms(), answer.asked...))
	}

	expected := []string{"ase setup --check", "ase setup", "ase setup --check"}
	if !slices.Equal(runs, expected) || !strings.Contains(output.String(), "too old") {
		t.Fatalf("ran %q, expected %q, printed %q", runs, expected, output.String())
	}
}
