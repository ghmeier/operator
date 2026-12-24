package shell

import (
	"fmt"
	"io"
	"os"
	"reflect"
	"testing"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

func openTerminal(t *testing.T) *os.File {
	t.Helper()
	controller, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skip("no pseudo-terminal:", err)
	}
	t.Cleanup(func() { controller.Close() })
	if err := unix.IoctlSetPointerInt(int(controller.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	number, err := unix.IoctlGetInt(int(controller.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	terminal, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { terminal.Close() })
	return terminal
}

func TestRunAttachedRestoresATerminalTheCommandLeftRaw(t *testing.T) {
	terminal := openTerminal(t)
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
