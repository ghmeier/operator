package terminalinput

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func pipe(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		writer.Close()
		reader.Close()
	})
	return reader, writer
}

type recorder struct {
	mouseEvents int
	keys        []string
}

func (events *recorder) Init() tea.Cmd { return nil }

func (events *recorder) View() string { return "" }

func (events *recorder) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case tea.MouseMsg:
		events.mouseEvents++
	case tea.KeyMsg:
		if message.Type == tea.KeyEnter {
			return events, tea.Quit
		}
		events.keys = append(events.keys, message.String())
	}
	return events, nil
}

func TestReaderDeliversEveryEventOfAFastScrollAsAMouseMessage(t *testing.T) {
	reader, writer := pipe(t)
	const scrolled = 200
	if _, err := writer.WriteString(strings.Repeat("\x1b[<64;40;9M", scrolled) + "\r"); err != nil {
		t.Fatal(err)
	}
	received := &recorder{}
	program := tea.NewProgram(received, tea.WithInput(NewReader(reader)), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler())

	_, err := program.Run()

	if err != nil {
		t.Fatal(err)
	}
	if received.mouseEvents != scrolled || len(received.keys) != 0 {
		t.Errorf("got %d mouse messages and keys %q, want %d mouse messages and no keys", received.mouseEvents, received.keys, scrolled)
	}
}

func TestReaderEndsAReadOnAWholeSequence(t *testing.T) {
	tests := []struct {
		name    string
		limit   int
		written string
		later   string
	}{
		{name: "a short read ending in escape does not wait", limit: 16, written: "a\x1b"},
		{name: "a short read ending in alt+[ does not wait", limit: 16, written: "a\x1b["},
		{name: "a cut character", limit: 4, written: "abcé"},
		{name: "a cut arrow key", limit: 3, written: "ab\x1b[A"},
		{name: "a mouse event that is still arriving", limit: 16, written: "\x1b[<64;4", later: "0;9M"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reader, writer := pipe(t)
			if _, err := writer.WriteString(test.written); err != nil {
				t.Fatal(err)
			}
			buffer := make([]byte, test.limit+reserve)
			result := make(chan string, 1)

			go func() {
				length, _ := NewReader(reader).Read(buffer)
				result <- string(buffer[:length])
			}()
			if test.later != "" {
				time.Sleep(50 * time.Millisecond)
				if _, err := writer.WriteString(test.later); err != nil {
					t.Fatal(err)
				}
			}

			select {
			case got := <-result:
				if want := test.written + test.later; got != want {
					t.Errorf("read %q, want %q", got, want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the read is still waiting")
			}
		})
	}
}
