package shell

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"golang.org/x/term"
)

var ErrInterrupted = errors.New("interrupted")

var RunCombined = func(ctx context.Context, arguments ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, arguments[0], arguments[1:]...)
	command.Cancel = func() error { return command.Process.Signal(syscall.SIGTERM) }
	command.WaitDelay = killedCommandGrace
	output, err := command.CombinedOutput()
	if succeededWithPipesLeftOpen(command, err) {
		return output, nil
	}
	return output, err
}

var RunAttached = func(input io.Reader, output, errorOutput io.Writer, arguments ...string) error {
	command := exec.Command(arguments[0], arguments[1:]...)
	command.Stdin, command.Stdout, command.Stderr = input, output, errorOutput
	if file, isFile := input.(*os.File); isFile {
		if state, err := term.GetState(int(file.Fd())); err == nil {
			defer term.Restore(int(file.Fd()), state)
		}
	}

	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	err := command.Run()
	signal.Stop(interrupts)

	if len(interrupts) > 0 {
		return ErrInterrupted
	}
	return err
}
