package plugin

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	registerScript = `if [ "$1" = add ] && [ -n "$FAIL_ADD" ]; then exit 1; fi
echo "ran $1"
echo "$1" >> "$RECORD"`
	fixText = "pears are not registered."
)

var fixCommands = [][]string{{"register", "remove"}, {"register", "add"}}

func registrationCheck(t *testing.T) (check Check, ran func() string) {
	t.Helper()
	record := filepath.Join(t.TempDir(), "ran")
	t.Setenv("RECORD", record)
	ran = func() string {
		content, _ := os.ReadFile(record)
		return string(content)
	}
	check = Check{Title: "pears", Run: func() []Finding {
		if strings.HasSuffix(ran(), "add\n") {
			return []Finding{{Severity: Passed, Text: "pears are registered."}}
		}
		return []Finding{{Severity: Problem, Text: fixText, FixCommands: fixCommands}}
	}}
	return check, ran
}

func fixReport(t *testing.T, answers string, interactive bool, check Check) (report string, problems bool) {
	t.Helper()
	host, err := buildHost(t, `plugins = ["first"]`, checkPlugin("first", check))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	problems, _ = host.writeReport(SetupStreams{Input: typed(t, answers), Output: &output, ErrorOutput: &output, Interactive: interactive}, false)
	return output.String(), problems
}

const fixQuestion = fixText + " Run register remove, then: register add now? [y/N] "

func TestSetupRunsTheFixCommandsInOrderOnAYesAndReportsWhatTheCheckFindsThen(t *testing.T) {
	useScripts(t, map[string]string{"register": registerScript})
	check, ran := registrationCheck(t)

	report, problems := fixReport(t, "y\n", true, check)

	if problems || ran() != "remove\nadd\n" {
		t.Fatalf("problems = %v, ran = %q, report:\n%s", problems, ran(), report)
	}
	assertInOrder(t, report, []string{fixQuestion + "ran remove\nran add\n\nPassed\n  pears are registered.\n"})
}

func TestSetupRunsNoFixCommandWhenTheAnswerIsEnter(t *testing.T) {
	useScripts(t, map[string]string{"register": registerScript})
	check, ran := registrationCheck(t)

	report, problems := fixReport(t, "\n", true, check)

	if !problems || ran() != "" || !strings.HasSuffix(report, fixQuestion) {
		t.Fatalf("problems = %v, ran = %q, report:\n%s", problems, ran(), report)
	}
}

func TestSetupWithoutATerminalPrintsTheFixCommandsAndAsksNothing(t *testing.T) {
	useScripts(t, map[string]string{"register": registerScript})
	check, ran := registrationCheck(t)

	report, _ := fixReport(t, "y\n", false, check)

	if ran() != "" || strings.Contains(report, "[y/N]") {
		t.Fatalf("ran = %q, report:\n%s", ran(), report)
	}
	assertInOrder(t, report, []string{fixText + "\n    Fix: Run: register remove, then: register add\n"})
}

func TestSetupNamesTheFixCommandThatFailedAndWhatIsLeftToRun(t *testing.T) {
	useScripts(t, map[string]string{"register": registerScript})
	t.Setenv("FAIL_ADD", "yes")
	check, _ := registrationCheck(t)

	report, problems := fixReport(t, "y\n", true, check)

	if !problems {
		t.Fatalf("report:\n%s", report)
	}
	assertInOrder(t, report, []string{"register add failed: exit status 1\nStill to run by hand: register add\n", "Problems\n  " + fixText})
}

func TestSetupEndsAsInterruptedAndSaysHowToCompleteTheFixWhenItsFirstCommandIsInterrupted(t *testing.T) {
	useScripts(t, map[string]string{"register": `kill -INT $PPID
/bin/sleep 0.2`})
	check, _ := registrationCheck(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(`plugins = ["first"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer

	_, interrupted := WriteSetup(SetupStreams{Input: typed(t, "y\n"), Output: &output, ErrorOutput: &output, Interactive: true}, path, []Plugin{checkPlugin("first", check)})

	left := "To complete the fix by hand: register remove, then: register add\n"
	if !interrupted || !strings.HasSuffix(output.String(), left) {
		t.Fatalf("interrupted = %v, report:\n%s", interrupted, output.String())
	}
}
