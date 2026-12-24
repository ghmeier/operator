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
	Install        string
	Update         string
	CheckCommand   []string
	SetupCommand   []string
	UnknownCommand string
}

var setupPrograms []SetupProgram

func RegisterSetupProgram(program SetupProgram) {
	setupPrograms = append(setupPrograms, program)
}

type SetupStreams struct {
	Input       io.Reader
	Output      io.Writer
	ErrorOutput io.Writer
	Interactive bool
}

func SetUpPrograms(streams SetupStreams) (interrupted bool) {
	for _, program := range setupPrograms {
		fmt.Fprintln(streams.Output)
		if setUpProgram(streams, program) {
			return true
		}
	}
	return false
}

func setUpProgram(streams SetupStreams, program SetupProgram) (interrupted bool) {
	if _, err := shell.LookPath(program.Name); err != nil {
		fmt.Fprintf(streams.Output, "%s is not installed. To install it: %s\n", program.Name, program.Install)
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
	case errors.As(err, &exit):
		return offerSetup(streams, program)
	case err != nil:
		writeIndented(streams.Output, fmt.Sprintf("%s could not run: %v", checkLine, err))
	}
	return false
}

func offerSetup(streams SetupStreams, program SetupProgram) (interrupted bool) {
	if !streams.Interactive {
		return false
	}
	setupLine := strings.Join(program.SetupCommand, " ")
	fmt.Fprintf(streams.Output, "Run %s now? [y/N] ", setupLine)
	answer, err := readLine(streams.Input)
	if err != nil {
		fmt.Fprintln(streams.Output)
	}
	if !slices.Contains([]string{"y", "yes"}, strings.ToLower(strings.TrimSpace(answer))) {
		return false
	}
	err = shell.RunAttached(streams.Input, streams.Output, streams.ErrorOutput, program.SetupCommand...)
	if errors.Is(err, shell.ErrInterrupted) {
		return true
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		writeIndented(streams.Output, fmt.Sprintf("%s could not run: %v", setupLine, err))
	}
	return false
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
