package plugin

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var fakeAlpha = SetupProgram{
	Name:           "alpha",
	Install:        "brew install alpha",
	Update:         "brew upgrade alpha",
	CheckCommand:   []string{"alpha", "setup", "--check"},
	SetupCommand:   []string{"alpha", "setup"},
	UnknownCommand: "unknown command 'setup'",
}

var fakeBeta = SetupProgram{
	Name:           "beta",
	Install:        "brew install beta",
	Update:         "brew upgrade beta",
	CheckCommand:   []string{"beta", "setup", "--check"},
	SetupCommand:   []string{"beta", "setup"},
	UnknownCommand: "unknown command 'setup'",
}

const incompleteScript = `if [ "$2" = --check ]; then echo "plugin missing"; exit 1; fi
read line; echo "setting up with $line"`

func useSetupPrograms(t *testing.T, scripts map[string]string, programs ...SetupProgram) {
	t.Helper()
	previous := setupPrograms
	t.Cleanup(func() { setupPrograms = previous })
	setupPrograms = programs
	directory := t.TempDir()
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", directory)
}

// A file, unlike a reader in memory, is handed to the programs as it is, the way a terminal is.
func typed(t *testing.T, text string) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "typed")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	return file
}

func programReport(input *os.File, interactive bool) string {
	var output bytes.Buffer
	SetUpPrograms(SetupStreams{Input: input, Output: &output, ErrorOutput: &output, Interactive: interactive})
	return output.String()
}

func TestSetUpProgramsReportsBothOutputsOfAnIncompleteCheckAndAsksNothingWithoutATerminal(t *testing.T) {
	useSetupPrograms(t, map[string]string{"alpha": `if [ "$2" = --check ]; then echo "plugin missing"; echo "no agent found" >&2; exit 1; fi
echo ran setup`}, fakeAlpha)

	report := programReport(typed(t, "y\n"), false)

	expected := "\nalpha setup --check\n  plugin missing\n  no agent found\n"
	if report != expected {
		t.Fatalf("report = %q, expected %q", report, expected)
	}
}

func TestSetUpProgramsSaysHowToInstallAMissingProgram(t *testing.T) {
	useSetupPrograms(t, nil, fakeAlpha)

	report := programReport(typed(t, ""), true)

	expected := "\n" + fakeAlpha.Name + " is not installed. To install it: " + fakeAlpha.Install + "\n"
	if report != expected {
		t.Fatalf("report = %q, expected %q", report, expected)
	}
}

func TestSetUpProgramsAsksForAnUpdateOfAProgramTooOldToHaveSetup(t *testing.T) {
	useSetupPrograms(t, map[string]string{"alpha": `echo "error: unknown command 'setup'" >&2; exit 1`}, fakeAlpha)

	report := programReport(typed(t, "y\n"), true)

	expected := "\nalpha setup --check\n  This alpha is too old to check its setup. To update it: " + fakeAlpha.Update + "\n"
	if report != expected {
		t.Fatalf("report = %q, expected %q", report, expected)
	}
}

func TestSetUpProgramsGivesUpOnACheckThatOutlivesTheTimeLimit(t *testing.T) {
	previous := checkTimeLimit
	t.Cleanup(func() { checkTimeLimit = previous })
	checkTimeLimit = 100 * time.Millisecond
	useSetupPrograms(t, map[string]string{"alpha": "exec /bin/sleep 5"}, fakeAlpha)
	started := time.Now()

	report := programReport(typed(t, "y\n"), true)

	expected := "\nalpha setup --check\n  alpha setup --check did not finish within 100ms.\n"
	if report != expected || time.Since(started) > 3*time.Second {
		t.Fatalf("report = %q after %s, expected %q", report, time.Since(started), expected)
	}
}

func TestSetUpProgramsRunsTheSetupOfAnIncompleteProgramOnlyWhenToldTo(t *testing.T) {
	useSetupPrograms(t, map[string]string{"alpha": incompleteScript, "beta": incompleteScript}, fakeAlpha, fakeBeta)

	report := programReport(typed(t, "yes\nthe answers\n\n"), true)

	expected := "\nalpha setup --check\n  plugin missing\nRun alpha setup now? [y/N] setting up with the answers\n" +
		"\nbeta setup --check\n  plugin missing\nRun beta setup now? [y/N] "
	if report != expected {
		t.Fatalf("report = %q, expected %q", report, expected)
	}
}

func TestSetUpProgramsOffersNothingForACompleteProgram(t *testing.T) {
	useSetupPrograms(t, map[string]string{"alpha": `echo "Everything is set up."`}, fakeAlpha)

	report := programReport(typed(t, "y\n"), true)

	if strings.Contains(report, "[y/N]") || !strings.Contains(report, "Everything is set up.") {
		t.Fatalf("report = %q", report)
	}
}

func TestSetUpProgramsLetsAnInterruptedSetupFinishAndOffersNoOther(t *testing.T) {
	useSetupPrograms(t, map[string]string{"alpha": `if [ "$2" = --check ]; then exit 1; fi
trap 'echo cleaned up; exit 130' INT
kill -INT $PPID
/bin/sleep 0.2
kill -INT $$
echo never interrupted`, "beta": incompleteScript}, fakeAlpha, fakeBeta)
	var output bytes.Buffer

	interrupted := SetUpPrograms(SetupStreams{Input: typed(t, "y\ny\n"), Output: &output, ErrorOutput: &output, Interactive: true})

	expected := "\nalpha setup --check\nRun alpha setup now? [y/N] cleaned up\n"
	if !interrupted || output.String() != expected {
		t.Fatalf("interrupted = %v, report = %q, expected %q", interrupted, output.String(), expected)
	}
}

func TestSetUpProgramsReadsAndPrintsAColoredCheckWithoutItsEscapeSequences(t *testing.T) {
	useSetupPrograms(t, map[string]string{
		"alpha": `printf "error: unknown \033[31mcommand\033[0m 'setup'\n"; exit 1`,
		"beta":  `printf '\033[2J\033]0;title\007\033[31mplugin missing\033[0m\n'; exit 1`,
	}, fakeAlpha, fakeBeta)

	report := programReport(typed(t, ""), false)

	expected := "\nalpha setup --check\n  This alpha is too old to check its setup. To update it: " + fakeAlpha.Update +
		"\n\nbeta setup --check\n  plugin missing\n"
	if report != expected {
		t.Fatalf("report = %q, expected %q", report, expected)
	}
}
