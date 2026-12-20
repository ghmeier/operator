package shell

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"os/exec"
	"strings"
)

const longestStreamedLine = 16 << 20

var Stream = func(ctx context.Context, onLine func(line []byte) error, arguments ...string) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var standardError bytes.Buffer
	command := exec.CommandContext(ctx, arguments[0], arguments[1:]...)
	command.WaitDelay = killedCommandGrace
	command.Stderr = &standardError
	output, err := command.StdoutPipe()
	if err != nil {
		return err
	}
	if err := command.Start(); err != nil {
		return commandError{message: err.Error(), cause: err}
	}
	lines := bufio.NewScanner(output)
	lines.Buffer(nil, longestStreamedLine)
	var refused error
	for refused == nil && lines.Scan() {
		refused = onLine(lines.Bytes())
	}
	refused = cmp.Or(refused, lines.Err())
	if refused != nil {
		stop()
	}
	failure := command.Wait()
	switch {
	case refused != nil:
		return refused
	case ctx.Err() != nil:
		return ctx.Err()
	case failure != nil:
		message := cmp.Or(strings.TrimSpace(standardError.String()), failure.Error())
		return commandError{message: message, cause: failure}
	}
	return errors.New(arguments[0] + " ended")
}
