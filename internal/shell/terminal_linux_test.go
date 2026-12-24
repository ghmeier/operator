package shell

import (
	"io"
	"os"
	"reflect"
	"testing"

	"golang.org/x/term"
)

func TestRunAttachedRestoresATerminalTheCommandLeftRaw(t *testing.T) {
	terminal, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skip("no pseudo-terminal:", err)
	}
	defer terminal.Close()
	before, err := term.GetState(int(terminal.Fd()))
	if err != nil {
		t.Fatal(err)
	}

	err = RunAttached(terminal, io.Discard, io.Discard, "stty", "raw", "-echo")

	after, stateErr := term.GetState(int(terminal.Fd()))
	if err != nil || stateErr != nil || !reflect.DeepEqual(after, before) {
		t.Fatalf("state = %+v, expected %+v, error = %v %v", after, before, err, stateErr)
	}
}
