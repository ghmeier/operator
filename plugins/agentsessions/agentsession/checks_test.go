package agentsession

import (
	"errors"
	"reflect"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

func TestChecksReportWhetherAseIsInstalledAndCanListSessions(t *testing.T) {
	list := [][]string{{"ase", "list"}}
	tests := []struct {
		name       string
		installed  bool
		listError  error
		severities []plugin.Severity
		runs       [][]string
	}{
		{"missing", false, nil, []plugin.Severity{plugin.Suggestion}, nil},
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
