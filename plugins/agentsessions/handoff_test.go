package agentsessions

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func limitedSession(fixture boardFixture, until time.Time) Session {
	session := fixture.mentioning("storefront-1", fixture.signIn)
	session.Limited = true
	session.LimitedUntil = until
	session.LastReply = Reply{Text: "The lint step still fails in sign_in.go.", At: session.LastActive}
	return session
}

func TestHandOffStartsTheOtherProviderInTheSameCheckoutAndBranchAfterConfirming(t *testing.T) {
	fixture, checkout := startFixture(t)
	fixture.second = &fakeProvider{program: "second-agent"}
	commands := recordWindowCommands(t)
	session := limitedSession(fixture, time.Time{})
	model := fixture.start(t, &fakeProvider{sessions: []Session{session}})

	plugintest.Press(t, model, "H")

	if question := statusLine(model); !strings.Contains(question, `Hand off "storefront-1" from fake to second?`) {
		t.Fatalf("status = %q", question)
	}
	if ran := commands.all(); len(ran) != 0 {
		t.Fatalf("ran %q before the person confirmed", ran)
	}

	plugintest.Press(t, model, "y")

	ran := commands.all()
	if len(ran) != 1 || len(ran[0]) != 6 {
		t.Fatalf("ran = %q", ran)
	}
	command := ran[0]
	if command[0] != "open-window" || command[1] != "--cwd="+checkout || command[2] != "second-agent" || command[4] != "storefront-1-second" {
		t.Fatalf("command = %q, expected the second provider in %s", command, checkout)
	}
	for _, expected := range []string{"fake", "usage limit", fixture.signIn.HeadBranch, fixture.signIn.URL, session.LastReply.Text} {
		if !strings.Contains(command[5], expected) {
			t.Errorf("prompt = %q, expected it to contain %q", command[5], expected)
		}
	}
}

func TestHandOffIsNotOfferedWhenNoOtherProviderCanStartASession(t *testing.T) {
	for name, second := range map[string]*fakeProvider{"the only provider": nil, "a provider that cannot start": {cannotStart: true}} {
		t.Run(name, func(t *testing.T) {
			fixture, _ := startFixture(t)
			fixture.second = second
			commands := recordWindowCommands(t)
			model := fixture.start(t, &fakeProvider{sessions: []Session{limitedSession(fixture, time.Time{})}})

			plugintest.Press(t, model, "H", "y")

			if help := helpLine(model); strings.Contains(help, "hand off session") || len(commands.all()) != 0 {
				t.Fatalf("help = %q, ran %q", help, commands.all())
			}
		})
	}
}

func TestLimitedSessionShowsTheLimitMarkInPlaceOfItsStatusUntilTheResetPasses(t *testing.T) {
	for _, status := range []Status{StatusBusy, StatusBlocked} {
		t.Run(string(status), func(t *testing.T) {
			clock := newMovableClock()
			fixture := newBoardFixture()
			fixture.now = clock.now
			session := limitedSession(fixture, clock.now().Add(time.Hour))
			session.Status = status
			model := fixture.start(t, &fakeProvider{sessions: []Session{session}})

			if line := lineWith(model, fixture.signIn.Title); !strings.Contains(line, defaultMark+"⛔") || strings.ContainsAny(line, "⚡❗") {
				t.Fatalf("line = %q, expected the limit mark alone", line)
			}

			clock.advance(2 * time.Hour)
			plugintest.Press(t, model, "r")

			if line := lineWith(model, fixture.signIn.Title); strings.Contains(line, "⛔") {
				t.Fatalf("line = %q, expected no limit mark after the reset", line)
			}
		})
	}
}

func TestListSessionsReportsWhetherASessionIsLimitedAndUntilWhen(t *testing.T) {
	fixture := newBoardFixture()
	until := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	client := fixture.serve(t, &fakeProvider{sessions: []Session{limitedSession(fixture, until)}})

	text, failed := client.Call(t, "list_sessions", nil)

	var listed []sessionSummary
	if err := json.Unmarshal([]byte(text), &listed); failed || err != nil || len(listed) != 1 {
		t.Fatalf("text = %q, failed = %v, err = %v", text, failed, err)
	}
	if !listed[0].Limited || listed[0].LimitedUntil == nil || !listed[0].LimitedUntil.Equal(until) {
		t.Fatalf("listed = %+v, expected limited until %v", listed[0], until)
	}
}

func TestHandOffFromThePullRequestBoardNamesThePlanAsTheSessionReportedIt(t *testing.T) {
	fixture, _ := startFixture(t)
	fixture.second = &fakeProvider{program: "second-agent"}
	commands := recordWindowCommands(t)
	session := limitedSession(fixture, time.Time{})
	session.Documents = []DocumentReference{{Repository: fixture.source.Name, File: samplePlan}}
	model := fixture.start(t, &fakeProvider{sessions: []Session{session}})

	plugintest.Press(t, model, "H", "y")

	ran := commands.all()
	if len(ran) != 1 || !strings.Contains(ran[0][len(ran[0])-1], "Plan: "+session.Documents[0].String()) {
		t.Fatalf("ran = %q, expected the plan as %s", ran, session.Documents[0])
	}
}

func TestHandOffOfASessionWithoutADirectoryNamesTheSession(t *testing.T) {
	const session = "night-shift"

	_, err := (&sessionStarter{}).start(startTarget{subject: session}, "Continue.")

	if err == nil || !strings.HasPrefix(err.Error(), "the directory of "+session) {
		t.Fatalf("error = %v, expected it to name %s", err, session)
	}
}
