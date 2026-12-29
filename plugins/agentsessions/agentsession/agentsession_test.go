package agentsession

import (
	"errors"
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
		PullRequests: []agentsessions.PullRequestReference{{Repository: "acme/storefront", Number: 7}}, WorksOn: []agentsessions.PullRequestReference{{Repository: "acme/storefront", Number: 7}}, Documents: []agentsessions.DocumentReference{{File: "plan/dates.md"}},
	}, {ID: "two", Status: agentsessions.StatusUnknown}}
	if err != nil || !reflect.DeepEqual(sessions, expected) {
		t.Fatalf("sessions = %+v, %v", sessions, err)
	}
	if !slices.Equal((*runs)[0], []string{"ase", "who", "--json"}) {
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
		{"id": "m2", "target": "@opr", "from": {"mailbox": "@cloud", "device": "vm", "description": "@cloud"}, "text": "Is it merged?", "sent_at": "2026-12-23T09:00:00Z"}]}`)

	answers, err := exchange{}.Answers()

	at := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	expected := []agentsessions.Answer{
		{ID: "m1", SessionID: "one", From: "another agent session", Text: "Rebased it.", At: at},
		{ID: "m2", Mailbox: "@cloud@vm", From: "@cloud", Text: "Is it merged?", At: at},
	}
	if err != nil || !reflect.DeepEqual(answers, expected) {
		t.Fatalf("answers = %+v, %v", answers, err)
	}
	if !slices.Equal((*runs)[0], []string{"ase", "inbox", "@opr"}) {
		t.Fatalf("ran %q", *runs)
	}
}

func aseIsInstalled(t *testing.T, installed bool) {
	t.Helper()
	original := shell.LookPath
	t.Cleanup(func() { shell.LookPath = original })
	shell.LookPath = func(program string) (string, error) {
		if !installed {
			return "", errors.New("not found")
		}
		return "/bin/" + program, nil
	}
}

func TestAnAgentHasItsOwnSessionsOnThisDevice(t *testing.T) {
	const here, limited = "one", "two"
	aseIsInstalled(t, true)
	programPrints(t, `{"sessions": [
		{"id": "one", "agent": "claude", "directory": "/work/storefront", "pull_requests": [{"repository": "acme/storefront", "number": 3}, {"repository": "acme/storefront", "number": 7}],
			"works_on": [{"repository": "acme/storefront", "number": 7}], "claimed_branches": [{"repository": "acme/storefront", "branch": "issue-12"}]},
		{"id": "two", "agent": "claude", "directory": "/work/billing", "usage_limit": {"resets_at": "2026-12-29T15:00:00Z"}},
		{"id": "three", "agent": "claude", "name": "claude in storefront, desktop"},
		{"id": "four", "agent": "codex", "directory": "/work/storefront"}]}`)

	sessions, err := Agent("claude").Sessions()

	expected := []agentsessions.Session{{
		ID: here, Directory: "/work/storefront", Status: agentsessions.StatusUnknown,
		PullRequests:    []agentsessions.PullRequestReference{{Repository: "acme/storefront", Number: 3}, {Repository: "acme/storefront", Number: 7}},
		WorksOn:         []agentsessions.PullRequestReference{{Repository: "acme/storefront", Number: 7}},
		ClaimedBranches: []agentsessions.BranchReference{{Repository: "acme/storefront", Branch: "issue-12"}},
	}, {
		ID: limited, Directory: "/work/billing", Status: agentsessions.StatusUnknown,
		Limited: true, LimitedUntil: time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC),
	}}
	if err != nil || !reflect.DeepEqual(sessions, expected) {
		t.Fatalf("sessions = %+v, %v", sessions, err)
	}
}

func TestAnAgentSaysWhenAseIsMissingOrTooOld(t *testing.T) {
	for name, test := range map[string]struct {
		installed bool
		expected  error
	}{"missing": {false, errNotInstalled}, "too old": {true, errTooOld}} {
		t.Run(name, func(t *testing.T) {
			aseIsInstalled(t, test.installed)
			programPrints(t, `{"sessions": [{"id": "one", "name": "claude in acme/storefront on main"}]}`)

			if _, err := Agent("claude").Sessions(); !errors.Is(err, test.expected) {
				t.Fatalf("error = %v, expected %v", err, test.expected)
			}
		})
	}
}

func TestTheQuestionsOfASessionAreReadFromTheInboxAndAnsweredOnStandardInput(t *testing.T) {
	const answer = "--help"
	runs := programPrints(t, `{"messages": [{"address": "question:a", "from": {"session": "one"}, "text": "Allow Bash?"},
		{"address": "question:b", "from": {"session": "two"}, "text": "Which size?", "detail": "For the desk",
		"options": [{"label": "Small", "description": "Fits"}], "multiple": true, "free_text": true}]}`)

	questions, listErr := exchange{}.Questions("two")
	expected := agentsessions.Question{
		Address: "question:b", Text: "Which size?", Detail: "For the desk", Options: []agentsessions.QuestionOption{{Label: "Small", Description: "Fits"}}, Multiple: true, FreeText: true,
	}
	answerErr := exchange{}.Answer(expected, answer)

	if listErr != nil || !reflect.DeepEqual(questions, []agentsessions.Question{expected}) {
		t.Errorf("questions = %+v, %v", questions, listErr)
	}
	if commands := [][]string{{"ase", "inbox", "--json"}, {"ase", "send", expected.Address, answer}}; answerErr != nil || !reflect.DeepEqual(*runs, commands) {
		t.Errorf("ran %q, expected %q, %v", *runs, commands, answerErr)
	}
}
