package shell

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunCombinedLetsACommandPastItsTimeLimitEndItself(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	output, _ := RunCombined(ctx, "sh", "-c", "trap 'echo ended its own child; exit' TERM; sleep 5 & wait")

	if strings.TrimSpace(string(output)) != "ended its own child" {
		t.Fatalf("output = %q", output)
	}
}

func TestRunCombinedSucceedsWhenAChildOfTheCommandKeepsTheOutputOpen(t *testing.T) {
	output, err := RunCombined(context.Background(), "sh", "-c", "sleep 5 & echo checked")

	if err != nil || strings.TrimSpace(string(output)) != "checked" {
		t.Fatalf("output = %q, error = %v", output, err)
	}
}
