package agentsession

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentsessions"
)

func programPrints(t *testing.T, output string) *[][]string {
	t.Helper()
	var runs [][]string
	originalRun, originalInput := shell.Run, shell.RunWithInput
	t.Cleanup(func() { shell.Run, shell.RunWithInput = originalRun, originalInput })
	shell.Run = func(arguments ...string) ([]byte, error) {
		runs = append(runs, arguments)
		return []byte(output), nil
	}
	shell.RunWithInput = func(input string, arguments ...string) ([]byte, error) {
		runs = append(runs, append(arguments, input))
		return []byte(output), nil
	}
	return &runs
}

func TestJoinedReadsTheSessionsTheProgramLists(t *testing.T) {
	runs := programPrints(t, `{"sessions": [{"id": "one", "branch": "issue-12"}, {"id": "two"}]}`)

	joined, err := exchange{}.Joined()

	if err != nil || !reflect.DeepEqual(joined, map[string]bool{"one": true, "two": true}) {
		t.Fatalf("joined = %v, %v", joined, err)
	}
	if !slices.Equal((*runs)[0], []string{"agent-session", "list"}) {
		t.Fatalf("ran %q", *runs)
	}
}

func TestSendGivesTheMessageOnStandardInputAndNamesTheMailboxForAnswers(t *testing.T) {
	const message = "Please rebase."
	runs := programPrints(t, "Sent.")

	err := exchange{}.Send("one", message)

	if expected := []string{"agent-session", "send", "--from", "@opr", "one", message}; err != nil || !slices.Equal((*runs)[0], expected) {
		t.Fatalf("ran %q, expected %q, %v", *runs, expected, err)
	}
}

func TestAnswersReadsTheMailbox(t *testing.T) {
	runs := programPrints(t, `{"messages": [{"id": "m1", "target": "@opr", "from": {"session": "one", "description": "another agent session"},
		"in_reply_to": "m0", "text": "Rebased it.", "sent_at": "2026-12-23T09:00:00Z"}]}`)

	answers, err := exchange{}.Answers()

	expected := []agentsessions.Answer{{ID: "m1", SessionID: "one", From: "another agent session", Text: "Rebased it.", At: time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)}}
	if err != nil || !reflect.DeepEqual(answers, expected) {
		t.Fatalf("answers = %+v, %v", answers, err)
	}
	if !slices.Equal((*runs)[0], []string{"agent-session", "inbox", "@opr"}) {
		t.Fatalf("ran %q", *runs)
	}
}
