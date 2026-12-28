package plugin

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

var fakeAlpha = SetupProgram{
	Name:           "alpha",
	Purpose:        "does the first thing",
	Install:        "installer alpha",
	InstallCommand: []string{"installer", "alpha"},
	Update:         "brew upgrade alpha",
	CheckCommand:   []string{"alpha", "setup", "--check"},
	SetupCommand:   []string{"alpha", "setup"},
	UnknownCommand: "unknown command 'setup'",
}

var fakeBeta = SetupProgram{
	Name:           "beta",
	Purpose:        "does the second thing",
	Install:        "installer beta",
	InstallCommand: []string{"installer", "beta"},
	Update:         "brew upgrade beta",
	CheckCommand:   []string{"beta", "setup", "--check"},
	SetupCommand:   []string{"beta", "setup"},
	UnknownCommand: "unknown command 'setup'",
}

const incompleteScript = `if [ "$2" = --check ]; then echo "plugin missing"; exit 1; fi
read line; echo "setting up with $line"`

const installerScript = `printf '#!/bin/sh\nif [ "$2" = --check ]; then echo "plugin missing"; exit 1; fi\necho set up\n' > "${0%/*}/$1"
/bin/chmod +x "${0%/*}/$1"
echo "installed $1"`

func useScripts(t *testing.T, scripts map[string]string) {
	t.Helper()
	directory := t.TempDir()
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", directory)
}

type usingPrograms []SetupProgram

func (programs usingPrograms) SetupPrograms() []SetupProgram { return programs }

func programPlugin(name string, programs ...SetupProgram) fakePlugin {
	return fakePlugin{name: name, setup: func(host *Host) error {
		host.AddChecksOf(usingPrograms(programs))
		return nil
	}}
}

func programHost(t *testing.T, programs ...SetupProgram) *Host {
	t.Helper()
	host, err := buildHost(t, `plugins = ["first"]`, programPlugin("first", programs...))
	if err != nil {
		t.Fatal(err)
	}
	return host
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

func answering(t *testing.T, output *bytes.Buffer, answers ...plugintest.SetupAnswer) SetupQuestions {
	t.Helper()
	questions := plugintest.AnswerSetup[SetupOption](t, answers...)
	questions.Echo = output
	return questions
}

func yes(question string) plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: question, Answer: true}
}

func no(question string) plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: question, Answer: false}
}

func enter(question string) plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: question}
}

func programReport(t *testing.T, input *os.File, answers []plugintest.SetupAnswer, programs ...SetupProgram) string {
	t.Helper()
	var output bytes.Buffer
	programHost(t, programs...).setUpPrograms(SetupStreams{Input: input, Output: &output, ErrorOutput: &output, Questions: answering(t, &output, answers...)})
	return output.String()
}

func unaskedProgramReport(t *testing.T, programs ...SetupProgram) string {
	t.Helper()
	var output bytes.Buffer
	programHost(t, programs...).setUpPrograms(SetupStreams{Input: typed(t, ""), Output: &output, ErrorOutput: &output})
	return output.String()
}

type answers = []plugintest.SetupAnswer

const runAlpha, runBeta = "Run alpha setup now?", "Run beta setup now?"

func TestSetUpProgramsReportsBothOutputsOfAnIncompleteCheckAndAsksNothingWithoutATerminal(t *testing.T) {
	useScripts(t, map[string]string{"alpha": `if [ "$2" = --check ]; then echo "plugin missing"; echo "no agent found" >&2; exit 1; fi
echo ran setup`})

	report := unaskedProgramReport(t, fakeAlpha)

	expected := "alpha setup --check\n  plugin missing\n  no agent found\n\n"
	if report != expected {
		t.Fatalf("report = %q, expected %q", report, expected)
	}
}

func TestSetUpProgramsAsksForAnUpdateOfAProgramTooOldToHaveSetup(t *testing.T) {
	useScripts(t, map[string]string{"alpha": `echo "error: unknown command 'setup'" >&2; exit 1`})

	report := programReport(t, typed(t, ""), nil, fakeAlpha)

	expected := "alpha setup --check\n  This alpha is too old to check its setup. To update it: " + fakeAlpha.Update + "\n\n"
	if report != expected {
		t.Fatalf("report = %q, expected %q", report, expected)
	}
}

func TestSetUpProgramsGivesUpOnACheckThatOutlivesTheTimeLimit(t *testing.T) {
	previous := checkTimeLimit
	t.Cleanup(func() { checkTimeLimit = previous })
	checkTimeLimit = 100 * time.Millisecond
	useScripts(t, map[string]string{"alpha": "exec /bin/sleep 5"})
	started := time.Now()

	report := programReport(t, typed(t, ""), nil, fakeAlpha)

	expected := "alpha setup --check\n  alpha setup --check did not finish within 100ms.\n\n"
	if report != expected || time.Since(started) > 3*time.Second {
		t.Fatalf("report = %q after %s, expected %q", report, time.Since(started), expected)
	}
}

func TestSetUpProgramsRunsTheSetupOfAnIncompleteProgramOnlyWhenToldTo(t *testing.T) {
	useScripts(t, map[string]string{"alpha": incompleteScript, "beta": incompleteScript})

	report := programReport(t, typed(t, "the answers\n"), answers{yes(runAlpha), enter(runBeta)}, fakeAlpha, fakeBeta)

	expected := "alpha setup --check\n  plugin missing\n" + runAlpha + "\nsetting up with the answers\n" +
		"\nbeta setup --check\n  plugin missing\n" + runBeta + "\n\n"
	if report != expected {
		t.Fatalf("report = %q, expected %q", report, expected)
	}
}

func TestSetUpProgramsOffersNothingForACompleteProgram(t *testing.T) {
	useScripts(t, map[string]string{"alpha": `echo "Everything is set up."`})

	report := programReport(t, typed(t, ""), nil, fakeAlpha)

	if !strings.Contains(report, "Everything is set up.") {
		t.Fatalf("report = %q", report)
	}
}

func TestSetUpProgramsLetsAnInterruptedSetupFinishAndOffersNoOther(t *testing.T) {
	useScripts(t, map[string]string{"alpha": `if [ "$2" = --check ]; then exit 1; fi
trap 'echo cleaned up; exit 130' INT
kill -INT $PPID
/bin/sleep 0.2
kill -INT $$
echo never interrupted`, "beta": incompleteScript})
	var output bytes.Buffer

	interrupted := programHost(t, fakeAlpha, fakeBeta).setUpPrograms(SetupStreams{Input: typed(t, ""), Output: &output, ErrorOutput: &output, Questions: answering(t, &output, yes(runAlpha))})

	expected := "alpha setup --check\n" + runAlpha + "\ncleaned up\n"
	if !interrupted || output.String() != expected {
		t.Fatalf("interrupted = %v, report = %q, expected %q", interrupted, output.String(), expected)
	}
}

func TestSetUpProgramsReadsAndPrintsAColoredCheckWithoutItsEscapeSequences(t *testing.T) {
	useScripts(t, map[string]string{
		"alpha": `printf "error: unknown \033[31mcommand\033[0m 'setup'\n"; exit 1`,
		"beta":  `printf '\033[2J\033]0;title\007\033[31mplugin missing\033[0m\n'; exit 1`,
	})

	report := unaskedProgramReport(t, fakeAlpha, fakeBeta)

	expected := "alpha setup --check\n  This alpha is too old to check its setup. To update it: " + fakeAlpha.Update +
		"\n\nbeta setup --check\n  plugin missing\n\n"
	if report != expected {
		t.Fatalf("report = %q, expected %q", report, expected)
	}
}

func installQuestion(plugin string, program SetupProgram) string {
	return fmt.Sprintf("%s can use %s, which %s. Install it with %s and set it up?", plugin, program.Name, program.Purpose, strings.Join(program.InstallCommand, " "))
}

func TestSetUpProgramsKnowsOnlyTheProgramsOfPluginsThatAreOn(t *testing.T) {
	useScripts(t, nil)
	host, err := buildHost(t, `plugins = ["on"]`, programPlugin("on", fakeAlpha), programPlugin("off", fakeBeta))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer

	host.setUpPrograms(SetupStreams{Output: &output})

	report := output.String()
	if !strings.Contains(report, fakeAlpha.Name) || strings.Contains(report, fakeBeta.Name) {
		t.Fatalf("report = %q", report)
	}
}

func TestSetUpProgramsInstallsAndSetsUpAMissingProgramAfterOneQuestion(t *testing.T) {
	useScripts(t, map[string]string{"installer": installerScript})

	report := programReport(t, typed(t, ""), answers{yes(installQuestion("first", fakeAlpha))}, fakeAlpha)

	expected := installQuestion("first", fakeAlpha) + "\ninstalled alpha\nalpha setup --check\n  plugin missing\nset up\n\n"
	if report != expected {
		t.Fatalf("report = %q, expected %q", report, expected)
	}
}

func TestSetUpProgramsInstallsNothingThatWasDeclined(t *testing.T) {
	useScripts(t, map[string]string{"installer": installerScript})

	report := programReport(t, typed(t, ""), answers{no(installQuestion("first", fakeAlpha))}, fakeAlpha)

	expected := installQuestion("first", fakeAlpha) + "\n" + "\n"
	if report != expected {
		t.Fatalf("report = %q, expected %q", report, expected)
	}
}

func TestSetUpProgramsOnlySaysHowToInstallWhenItCannotAskOrInstall(t *testing.T) {
	cases := map[string]struct {
		scripts     map[string]string
		interactive bool
	}{
		"no terminal":  {scripts: map[string]string{"installer": installerScript}},
		"no installer": {interactive: true},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			useScripts(t, test.scripts)

			var report string
			if test.interactive {
				report = programReport(t, typed(t, ""), nil, fakeAlpha)
			} else {
				report = unaskedProgramReport(t, fakeAlpha)
			}

			expected := fakeAlpha.Name + " is not installed. To install it: " + fakeAlpha.Install + "\n\n"
			if report != expected {
				t.Fatalf("report = %q, expected %q", report, expected)
			}
		})
	}
}

func TestSetUpProgramsSaysWhyAnInstallDidNotHelpAndGoesOnToTheNextProgram(t *testing.T) {
	for name, test := range map[string]struct{ installer, said string }{
		"failed":          {"exit 1", "installer alpha failed: exit status 1\n"},
		"not on the PATH": {"exit 0", "alpha is installed, but it is not on the PATH.\n"},
		"too old":         {`/bin/cp "${0%/*}/old" "${0%/*}/$1"`, "alpha setup --check\n  This alpha is too old to check its setup. To update it: " + fakeAlpha.Update + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			useScripts(t, map[string]string{"installer": test.installer, "old": `echo "error: unknown command 'setup'" >&2; exit 1`})

			asked := answers{yes(installQuestion("first", fakeAlpha)), no(installQuestion("first", fakeBeta))}

			report := programReport(t, typed(t, ""), asked, fakeAlpha, fakeBeta)

			expected := installQuestion("first", fakeAlpha) + "\n" + test.said + "\n" + installQuestion("first", fakeBeta) + "\n\n"
			if report != expected {
				t.Fatalf("report = %q, expected %q", report, expected)
			}
		})
	}
}

func TestSetupStopsWithoutAReportAfterAnInterruptedInstall(t *testing.T) {
	useScripts(t, map[string]string{"installer": `trap 'exit 130' INT
kill -INT $PPID
/bin/sleep 0.2
kill -INT $$`})
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(`plugins = ["first"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer

	questions := answering(t, &output, yes(installQuestion("first", fakeAlpha)))

	_, interrupted := WriteSetup(SetupStreams{Input: typed(t, ""), Output: &output, ErrorOutput: &output, Questions: questions}, path, []Plugin{programPlugin("first", fakeAlpha, fakeBeta)})

	expected := "Configuration: " + path + "\n\n" + installQuestion("first", fakeAlpha) + "\n"
	if !interrupted || output.String() != expected {
		t.Fatalf("interrupted = %v, report = %q, expected %q", interrupted, output.String(), expected)
	}
}

func TestSetUpProgramsOffersNoSetupWithoutAnyOfTheProgramsOneNeeds(t *testing.T) {
	needy := fakeAlpha
	needy.NeedsOneOf = []string{"gamma", "delta"}
	installOnly := strings.Replace(installQuestion("first", needy), " and set it up", "", 1)
	for name, test := range map[string]struct {
		scripts map[string]string
		asked   string
		answers answers
	}{
		"installed": {scripts: map[string]string{"alpha": incompleteScript}},
		"missing":   {scripts: map[string]string{"installer": installerScript}, asked: installOnly + "\ninstalled alpha\n", answers: answers{yes(installOnly)}},
	} {
		t.Run(name, func(t *testing.T) {
			useScripts(t, test.scripts)

			report := programReport(t, typed(t, ""), test.answers, needy)

			expected := test.asked + "alpha needs gamma or delta on the PATH to be set up.\n\n"
			if report != expected {
				t.Fatalf("report = %q, expected %q", report, expected)
			}
		})
	}
}

func TestSetupReportsOnAProgramItHasJustInstalled(t *testing.T) {
	useScripts(t, map[string]string{"installer": installerScript})
	installed := Finding{Severity: Passed, Text: "alpha is here"}
	checking := fakePlugin{name: "first", setup: func(host *Host) error {
		host.AddChecksOf(usingPrograms{fakeAlpha})
		host.AddCheck(Check{Title: "alpha", Run: func() []Finding {
			return []Finding{ProgramFinding(fakeAlpha.Name, Finding{Severity: Problem, Text: "alpha is missing"}), installed}
		}})
		return nil
	}}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("plugins = [\"first\"]\n[editor]\nname = \"Editor\"\ncommand = [\"installer\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer

	questions := answering(t, &output, yes(installQuestion("first", fakeAlpha)))

	problems, _ := WriteSetup(SetupStreams{Input: typed(t, ""), Output: &output, ErrorOutput: &output, Questions: questions}, path, []Plugin{checking})

	if problems {
		t.Fatalf("report:\n%s", output.String())
	}
	assertInOrder(t, output.String(), []string{"Configuration: " + path, installQuestion("first", fakeAlpha), installed.Text, referenceLine})
}

func TestSetUpProgramsRunsNothingMoreAfterAnInterruptedQuestion(t *testing.T) {
	useScripts(t, map[string]string{"alpha": incompleteScript, "beta": incompleteScript})
	var output bytes.Buffer
	questions := answering(t, &output, plugintest.SetupAnswer{Question: runAlpha, Answer: ErrSetupInterrupted})

	interrupted := programHost(t, fakeAlpha, fakeBeta).setUpPrograms(SetupStreams{Input: typed(t, ""), Output: &output, ErrorOutput: &output, Questions: questions})

	if !interrupted || !strings.HasSuffix(output.String(), runAlpha+"\n") {
		t.Fatalf("interrupted = %v, report = %q", interrupted, output.String())
	}
}
