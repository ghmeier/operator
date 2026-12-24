package shell

import (
	"context"
	"errors"
	"io"
	"os/exec"
)

var RunCombined = func(ctx context.Context, arguments ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, arguments[0], arguments[1:]...)
	command.WaitDelay = killedCommandGrace
	output, err := command.CombinedOutput()
	if errors.Is(err, exec.ErrWaitDelay) && command.ProcessState != nil && command.ProcessState.Success() {
		return output, nil
	}
	return output, err
}

var RunAttached = func(input io.Reader, output, errorOutput io.Writer, arguments ...string) error {
	command := exec.Command(arguments[0], arguments[1:]...)
	command.Stdin, command.Stdout, command.Stderr = input, output, errorOutput
	return command.Run()
}
