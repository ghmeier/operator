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

func TestSessionsReadsTheSessionsTheProgramLists(t *testing.T) {
	runs := programPrints(t, `{"sessions": [{"id": "one", "name": "claude in acme/storefront on issue-12, desktop", "repository": "acme/storefront",
		"branch": "issue-12", "status": "busy", "last_active": "2026-12-23T09:00:00Z", "last_reply": {"text": "Done.", "at": "2026-12-23T08:00:00Z"},
		"pull_requests": [{"repository": "acme/storefront", "number": 7}], "documents": [{"file": "plan/dates.md"}]},
		{"id": "two", "status": "asleep"}]}`)

	sessions, err := exchange{}.Sessions()

	expected := []agentsessions.Session{{
		ID: "one", Name: "claude in acme/storefront on issue-12, desktop", Repository: "acme/storefront", Branch: "issue-12",
		Status: agentsessions.StatusBusy, LastActive: time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC),
		LastReply:    agentsessions.Reply{Text: "Done.", At: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)},
		PullRequests: []agentsessions.PullRequestReference{{Repository: "acme/storefront", Number: 7}}, Documents: []agentsessions.DocumentReference{{File: "plan/dates.md"}},
	}, {ID: "two", Status: agentsessions.StatusUnknown}}
	if err != nil || !reflect.DeepEqual(sessions, expected) {
		t.Fatalf("sessions = %+v, %v", sessions, err)
	}
	if !slices.Equal((*runs)[0], []string{"ase", "list"}) {
		t.Fatalf("ran %q", *runs)
	}
}

func TestSendGivesTheMessageOnStandardInputAndNamesTheMailboxForAnswers(t *testing.T) {
	const message = "Please rebase."
	runs := programPrints(t, "Sent.")

	err := exchange{}.Send("one", message)

	if expected := []string{"ase", "send", "--from", "@opr", "one", message}; err != nil || !slices.Equal((*runs)[0], expected) {
		t.Fatalf("ran %q, expected %q, %v", *runs, expected, err)
	}
}

func TestAnswersReadsTheMailbox(t *testing.T) {
	runs := programPrints(t, `{"messages": [{"id": "m1", "target": "@opr", "from": {"session": "one", "description": "another agent session"},
		"in_reply_to": "m0", "text": "Rebased it.", "sent_at": "2026-12-23T09:00:00Z"},
		{"id": "m2", "target": "@opr", "from": {"mailbox": "@cloud", "device": "vm", "description": "@cloud"}, "text": "Is it merged?", "sent_at": "2026-12-23T09:00:00Z",
		"user_words": {"text": "Yes, ask", "at": "2026-12-23T08:59:00Z", "after": "Shall I ask?"}}]}`)

	answers, err := exchange{}.Answers()

	at := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	expected := []agentsessions.Answer{
		{ID: "m1", SessionID: "one", From: "another agent session", Text: "Rebased it.", At: at},
		{ID: "m2", Mailbox: "@cloud@vm", From: "@cloud", Text: "Is it merged?", At: at,
			UserWords: agentsessions.UserWords{Text: "Yes, ask", After: "Shall I ask?"}},
	}
	if err != nil || !reflect.DeepEqual(answers, expected) {
		t.Fatalf("answers = %+v, %v", answers, err)
	}
	if !slices.Equal((*runs)[0], []string{"ase", "inbox", "@opr"}) {
		t.Fatalf("ran %q", *runs)
	}
}
