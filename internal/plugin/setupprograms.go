package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/shell"
)

type SetupProgram struct {
	Name           string
	Purpose        string
	Install        string
	InstallCommand []string
	Update         string
	CheckCommand   []string
	SetupCommand   []string
	UnknownCommand string
	NeedsOneOf     []string
}

type UsingPrograms interface {
	SetupPrograms() []SetupProgram
}

type pendingSetupProgram struct {
	plugin  string
	program SetupProgram
}

type SetupStreams struct {
	Input       io.Reader
	Output      io.Writer
	ErrorOutput io.Writer
	Interactive bool
}

func (host *Host) setUpPrograms(streams SetupStreams) (interrupted bool) {
	for _, added := range host.setupPrograms {
		if setUpProgram(streams, added) {
			return true
		}
		fmt.Fprintln(streams.Output)
	}
	return false
}

func setUpProgram(streams SetupStreams, added pendingSetupProgram) (interrupted bool) {
	program := added.program
	installedNow := false
	if !onPath(program.Name) {
		if installedNow, interrupted = offerInstall(streams, added); !installedNow {
			return interrupted
		}
	}
	if !program.canBeSetUp() {
		fmt.Fprintf(streams.Output, "%s needs %s on the PATH to be set up.\n", program.Name, strings.Join(program.NeedsOneOf, " or "))
		return false
	}
	checkLine := strings.Join(program.CheckCommand, " ")
	fmt.Fprintln(streams.Output, checkLine)

	ctx, cancel := context.WithTimeout(context.Background(), checkTimeLimit)
	defer cancel()
	combined, err := shell.RunCombined(ctx, program.CheckCommand...)
	output := ansi.Strip(string(combined))
	tooOld := err != nil && strings.Contains(output, program.UnknownCommand)
	if !tooOld && output != "" {
		writeIndented(streams.Output, output)
	}

	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		writeIndented(streams.Output, fmt.Sprintf("%s did not finish within %s.", checkLine, checkTimeLimit))
	case tooOld:
		writeIndented(streams.Output, fmt.Sprintf("This %s is too old to check its setup. To update it: %s", program.Name, program.Update))
	case errors.As(err, &exit) && installedNow:
		return runSetup(streams, program)
	case errors.As(err, &exit):
		return offerSetup(streams, program)
	case err != nil:
		writeIndented(streams.Output, fmt.Sprintf("%s could not run: %v", checkLine, err))
	}
	return false
}

func (program SetupProgram) canBeSetUp() bool {
	return len(program.NeedsOneOf) == 0 || slices.ContainsFunc(program.NeedsOneOf, onPath)
}

func onPath(program string) bool {
	_, err := shell.LookPath(program)
	return err == nil
}

func offerInstall(streams SetupStreams, added pendingSetupProgram) (installed, interrupted bool) {
	program := added.program
	if !streams.Interactive || len(program.InstallCommand) == 0 || !onPath(program.InstallCommand[0]) {
		fmt.Fprintf(streams.Output, "%s is not installed. To install it: %s\n", program.Name, program.Install)
		return false, false
	}
	installLine := strings.Join(program.InstallCommand, " ")
	question := fmt.Sprintf("%s can use %s, which %s. Install it with %s", added.plugin, program.Name, program.Purpose, installLine)
	if program.canBeSetUp() {
		question += " and set it up"
	}
	if !confirm(streams, question+"?", false) {
		return false, false
	}
	err := shell.RunAttached(streams.Input, streams.Output, streams.ErrorOutput, program.InstallCommand...)
	switch {
	case errors.Is(err, shell.ErrInterrupted):
		return false, true
	case err != nil:
		fmt.Fprintf(streams.Output, "%s failed: %v\n", installLine, err)
		return false, false
	case !onPath(program.Name):
		fmt.Fprintf(streams.Output, "%s is installed, but it is not on the PATH.\n", program.Name)
		return false, false
	}
	return true, false
}

func offerSetup(streams SetupStreams, program SetupProgram) (interrupted bool) {
	if !streams.Interactive {
		return false
	}
	if !confirm(streams, fmt.Sprintf("Run %s now?", strings.Join(program.SetupCommand, " ")), false) {
		return false
	}
	return runSetup(streams, program)
}

func runSetup(streams SetupStreams, program SetupProgram) (interrupted bool) {
	err := shell.RunAttached(streams.Input, streams.Output, streams.ErrorOutput, program.SetupCommand...)
	if errors.Is(err, shell.ErrInterrupted) {
		return true
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		writeIndented(streams.Output, fmt.Sprintf("%s could not run: %v", strings.Join(program.SetupCommand, " "), err))
	}
	return false
}

func confirm(streams SetupStreams, question string, enterMeansYes bool) bool {
	choices := "[y/N]"
	if enterMeansYes {
		choices = "[Y/n]"
	}
	answer, ended := ask(streams, question+" "+choices+" ")
	if answer == "" {
		return enterMeansYes && !ended
	}
	return slices.Contains([]string{"y", "yes"}, strings.ToLower(answer))
}

func ask(streams SetupStreams, prompt string) (answer string, ended bool) {
	fmt.Fprint(streams.Output, prompt)
	line, err := readLine(streams.Input)
	if err != nil {
		fmt.Fprintln(streams.Output)
	}
	return strings.TrimSpace(line), err != nil
}

// Reading one byte at a time leaves anything typed after the answer for the program that runs next.
func readLine(input io.Reader) (string, error) {
	var line []byte
	next := make([]byte, 1)
	for {
		count, err := input.Read(next)
		if count > 0 {
			if next[0] == '\n' {
				return string(line), nil
			}
			line = append(line, next[0])
		}
		if err != nil {
			return string(line), err
		}
	}
}

func writeIndented(out io.Writer, text string) {
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if line != "" {
			line = "  " + line
		}
		fmt.Fprintln(out, line)
	}
}
