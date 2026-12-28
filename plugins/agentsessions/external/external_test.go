package external

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentsessions"
)

func programPrints(t *testing.T, output string, err error) *[][]string {
	t.Helper()
	var runs [][]string
	original := shell.Run
	t.Cleanup(func() { shell.Run = original })
	shell.Run = func(arguments ...string) ([]byte, error) {
		runs = append(runs, arguments)
		return []byte(output), err
	}
	return &runs
}

func newTestProvider(t *testing.T) agentsessions.Provider {
	t.Helper()
	made, err := newProvider(agentsessions.ProviderSettings{Command: []string{"agents", "--team"}})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func TestSessionsReadsWhatTheProgramLists(t *testing.T) {
	runs := programPrints(t, `{"sessions": [
		{"id": "a/1", "name": "Sign-in", "repository": "acme/storefront", "branch": "feature/sign-in", "status": "busy", "last_active": "2026-11-25T09:00:00Z",
		 "pull_requests": [{"repository": "acme/storefront", "number": 1}], "documents": [{"file": "plan/sign-in.md"}, {"repository": "acme/billing", "file": "plan/invoices.md"}],
		 "url": "https://agents.test/a/1", "last_reply": {"text": "Done.", "at": "2026-11-25T08:59:00Z"}},
		{"id": "b", "status": "asleep"}
	]}`, nil)

	sessions, err := newTestProvider(t).Sessions()

	expected := []agentsessions.Session{
		{ID: "a/1", Name: "Sign-in", Repository: "acme/storefront", Branch: "feature/sign-in", Status: agentsessions.StatusBusy,
			LastActive:   time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC),
			PullRequests: []agentsessions.PullRequestReference{{Repository: "acme/storefront", Number: 1}}, WorksOn: []agentsessions.PullRequestReference{{Repository: "acme/storefront", Number: 1}}, Documents: []agentsessions.DocumentReference{{File: "plan/sign-in.md"}, {Repository: "acme/billing", File: "plan/invoices.md"}},
			URL: "https://agents.test/a/1", LastReply: agentsessions.Reply{Text: "Done.", At: time.Date(2026, 11, 25, 8, 59, 0, 0, time.UTC)}},
		{ID: "b", Name: "b", Status: agentsessions.StatusUnknown},
	}
	if err != nil || !reflect.DeepEqual(sessions, expected) {
		t.Fatalf("sessions = %+v, err = %v", sessions, err)
	}
	if len(*runs) != 1 || !slices.Equal((*runs)[0], []string{"agents", "--team", "list"}) {
		t.Fatalf("runs = %q", *runs)
	}
}

func TestSessionsRunsTheProgramOnceForBoardsThatLoadTogether(t *testing.T) {
	runs := programPrints(t, `{"sessions": []}`, nil)
	made := newTestProvider(t)

	made.Sessions()
	made.Sessions()

	if len(*runs) != 1 {
		t.Fatalf("the program ran %d times", len(*runs))
	}
}

func TestSessionsReportsAProgramThatFailsOrPrintsSomethingElse(t *testing.T) {
	for name, printed := range map[string]struct {
		output   string
		err      error
		expected string
	}{
		"fails":               {err: errors.New("sign in first"), expected: "sign in first"},
		"is not JSON":         {output: "hello", expected: "reading the sessions"},
		"leaves out id":       {output: `{"sessions": [{"name": "x"}]}`, expected: "has no id"},
		"gives a file as url": {output: `{"sessions": [{"id": "x", "url": "/tmp/x"}]}`, expected: "not a web address"},
	} {
		t.Run(name, func(t *testing.T) {
			programPrints(t, printed.output, printed.err)

			_, err := newTestProvider(t).Sessions()

			if err == nil || !strings.Contains(err.Error(), printed.expected) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestSendGivesTheProgramTheSessionAndTheMessage(t *testing.T) {
	var input string
	var command []string
	original := shell.RunWithInput
	t.Cleanup(func() { shell.RunWithInput = original })
	shell.RunWithInput = func(text string, arguments ...string) ([]byte, error) {
		input, command = text, arguments
		return nil, errors.New("the session is archived")
	}

	err := newTestProvider(t).Send(agentsessions.Session{ID: "a/1"}, "Please rebase.")

	if input != "Please rebase." || !slices.Equal(command, []string{"agents", "--team", "send", "a/1"}) {
		t.Fatalf("input = %q, command = %q", input, command)
	}
	if err == nil || err.Error() != "the session is archived" {
		t.Fatalf("err = %v", err)
	}
}

func streamLines(t *testing.T, lines ...string) *[]string {
	t.Helper()
	command := new([]string)
	original := shell.Stream
	t.Cleanup(func() { shell.Stream = original })
	shell.Stream = func(_ context.Context, onLine func([]byte) error, arguments ...string) error {
		*command = arguments
		for _, line := range lines {
			if err := onLine([]byte(line)); err != nil {
				return err
			}
		}
		return nil
	}
	return command
}

func TestWatchReadsEachLineOfTheConversation(t *testing.T) {
	command := streamLines(t,
		`{"message": {"from": "you", "text": "Rebase it.", "at": "2026-11-25T09:00:00Z"}}`,
		`{"status": "busy", "detail": "Rebasing"}`,
		`{"message": {"from": "Parent agent", "text": "Report back."}}`,
	)
	var updates []agentsessions.ChatUpdate

	err := newTestProvider(t).(*provider).Watch(context.Background(), agentsessions.Session{ID: "a/1"}, func(update agentsessions.ChatUpdate) { updates = append(updates, update) })

	expected := []agentsessions.ChatUpdate{
		{Message: &agentsessions.ChatMessage{FromPerson: true, Text: "Rebase it.", At: time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)}},
		{Status: agentsessions.StatusBusy, Detail: "Rebasing"},
		{Message: &agentsessions.ChatMessage{Sender: "Parent agent", Text: "Report back."}},
	}
	if err != nil || !reflect.DeepEqual(updates, expected) || !slices.Equal(*command, []string{"agents", "--team", "watch", "a/1"}) {
		t.Fatalf("updates = %+v, command = %q, err = %v", updates, *command, err)
	}
}

func TestWatchRefusesAMessageThatDoesNotSayWhoItIsFrom(t *testing.T) {
	streamLines(t, `{"message": {"text": "Hi"}}`)

	err := newTestProvider(t).(*provider).Watch(context.Background(), agentsessions.Session{ID: "a/1"}, func(agentsessions.ChatUpdate) {})

	if err == nil || !strings.Contains(err.Error(), "who it is from") {
		t.Fatalf("err = %v", err)
	}
}

func TestSessionsReadLimitedAndWhenTheLimitEnds(t *testing.T) {
	programPrints(t, `{"sessions": [
		{"id": "a", "limited": true, "resets_at": "2026-12-20T15:00:00Z"},
		{"id": "b", "limited": true},
		{"id": "c"}
	]}`, nil)

	sessions, err := newTestProvider(t).Sessions()

	resetsAt := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	if err != nil || len(sessions) != 3 {
		t.Fatalf("sessions = %+v, err = %v", sessions, err)
	}
	if !sessions[0].Limited || !sessions[0].LimitedUntil.Equal(resetsAt) || !sessions[1].Limited || !sessions[1].LimitedUntil.IsZero() || sessions[2].Limited {
		t.Fatalf("sessions = %+v, expected the first limited until %v, the second limited without a time, the third not limited", sessions, resetsAt)
	}
}
