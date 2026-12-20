package shell

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStreamGivesEachLineWhileTheCommandRunsAndStopsItWhenCancelled(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var lines []string
	started := time.Now()

	err := Stream(ctx, func(line []byte) error {
		lines = append(lines, string(line))
		if len(lines) == 2 {
			stop()
		}
		return nil
	}, "sh", "-c", "echo one; echo two; exec sleep 30")

	if !slices.Equal(lines, []string{"one", "two"}) || !errors.Is(err, context.Canceled) {
		t.Fatalf("lines = %q, err = %v", lines, err)
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Fatalf("the command was stopped after %s", took)
	}
}

func TestStreamReportsWhyItEnded(t *testing.T) {
	for name, test := range map[string]struct {
		script   string
		onLine   error
		expected string
	}{
		"the command fails":    {script: "echo went wrong >&2; exit 1", expected: "went wrong"},
		"the command ends":     {script: "true", expected: "sh ended"},
		"a line is not usable": {script: "echo one; exec sleep 30", onLine: errors.New("not usable"), expected: "not usable"},
	} {
		t.Run(name, func(t *testing.T) {
			err := Stream(context.Background(), func([]byte) error { return test.onLine }, "sh", "-c", test.script)

			if err == nil || !strings.Contains(err.Error(), test.expected) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
