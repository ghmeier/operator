package operator

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/agentsessions"
	"github.com/ghmeier/operator/plugins/events"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

func startOperatorWithHistory(t *testing.T) *liveOperator {
	t.Helper()
	registerFakeSessions()
	return startOperatorWithPlugins(t, "[agent_sessions]\nproviders = [\""+listedSession.Provider+"\"]\n", []string{agentsessions.BoardName, events.BoardName})
}

func (live *liveOperator) waitUntilSaved(text string) {
	live.t.Helper()
	eventually(live.t, "the history never had "+text, func() bool {
		found, failed := live.client.Call(live.t, "search_events", map[string]any{"query": text})
		return !failed && strings.Contains(found, text)
	})
}

func TestAFreshTurnIsGivenTheStateOfThePullRequestsItsEventsAndSessionsNameAndTheMessagesThatNamedThem(t *testing.T) {
	live := startOperatorWithHistory(t)
	sent := plugin.Event{Board: agentsessions.BoardName, RowKey: "fake_sessions/abc", Kind: agentsessions.EventSessionMessage, Summary: "to storefront-fix: rebase", Detail: "Rebase " + live.signIn.Label() + " onto main."}
	other := plugin.Event{Board: agentsessions.BoardName, Kind: agentsessions.EventSessionMessage, Summary: "to someone: unrelated", Detail: "Look at #10."}
	sent.Actor = "agent"
	live.publish(sent, other)
	var filler []plugin.Event
	for index := range pullRequestEventCount * 2 {
		filler = append(filler, plugin.Event{Board: pullrequests.BoardName, RowKey: live.signIn.URL, Kind: pullrequests.EventOpened, Summary: fmt.Sprintf("filler %02d", index)})
	}
	live.publish(filler...)
	live.publish(other)
	live.waitUntilSaved(filler[len(filler)-1].Summary)
	live.waitUntilSaved(other.Detail)

	reply := plugin.Event{Board: agentsessions.BoardName, Kind: agentsessions.EventSessionReply, Summary: "someone: ready", Detail: fmt.Sprintf("Please merge #%d.", live.tidy.Number)}
	live.publish(reply, plugin.Event{Board: pullrequests.BoardName, RowKey: live.signIn.URL, Kind: pullrequests.EventCIFailed, Summary: "CI failed"})
	prompt := live.nextPrompt()

	if line := lineContaining(t, prompt, sent.Summary); !strings.Contains(line, "by an agent") {
		t.Fatalf("the message is listed as %q", line)
	}
	if strings.Contains(prompt, filler[0].Summary) || !strings.Contains(prompt, filler[len(filler)-1].Summary) || !strings.Contains(prompt, "search_events has older ones") {
		t.Fatalf("the busy pull request's history is not cut as expected:\n%s", prompt)
	}
	ofEvent, ofReply := strings.Index(prompt, `"title":"`+live.signIn.Title+`"`), strings.Index(prompt, `"title":"`+live.tidy.Title+`"`)
	if ofEvent < 0 || ofReply < ofEvent {
		t.Fatalf("the pull request of the event is at %d and the one the session named at %d:\n%s", ofEvent, ofReply, prompt)
	}
	for _, expected := range []string{sent.Detail, listedSession.ID + " | " + listedSession.Name} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("prompt lacks %q:\n%s", expected, prompt)
		}
	}
	if strings.Contains(prompt, other.Detail) || strings.Contains(prompt, `"draft"`) || strings.Contains(prompt, "\n\n\n") {
		t.Fatalf("prompt has what it should leave out:\n%s", prompt)
	}
}

func TestTheNextFreshTurnIsGivenWhatTheUserSaidAndWhatAFailedTurnWasStartedBy(t *testing.T) {
	live := startOperatorWithHistory(t)
	said := "Hold #1 until Monday."
	live.showOperator()
	live.say(said)
	live.nextPrompt()
	live.waitForEvent(eventTurn)
	live.provider.setOutcome("", errors.New("claude is not logged in"))

	woke := live.wakeWith(pullrequests.EventApproved)
	second := live.nextPrompt()
	live.waitForEvent(eventFailed)
	live.wakeWith(pullrequests.EventCIFailed)
	third := live.nextPrompt()

	if !live.provider.settings.StartFresh {
		t.Fatal("turns do not start fresh with events on")
	}
	if strings.Count(second, said) != 1 || !strings.Contains(second, "You answered: Nothing to do") {
		t.Fatalf("second prompt:\n%s", second)
	}
	if !strings.Contains(third, "it was started by "+woke.Kind+" "+woke.Summary) || !strings.Contains(third, "claude is not logged in") {
		t.Fatalf("third prompt:\n%s", third)
	}
}

func TestAFreshPromptLeavesOutTheOldestHistoryOverTheLimitAndSaysSo(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	var history []plugin.Event
	for index := range historyLength/historyDetailLength + 10 {
		history = append(history, plugin.Event{Kind: agentsessions.EventSessionReply, Summary: fmt.Sprintf("reply %03d", index), Detail: strings.Repeat("x", historyDetailLength), Time: now.Add(time.Duration(index) * time.Second)})
	}
	asked := plugin.Event{Kind: eventMessage, Summary: "Keep the old API.", Detail: "Keep the old API.", Time: now.Add(-time.Hour)}
	open := todo{ID: "t1", Title: "Hold auto-merge", Detail: "Until the backfill has run.", Assignee: assignee{Kind: assignedToOperator}}
	longBefore := func(event plugin.Event, document turnDocument) pastTurns {
		event.Time = now.Add(-24 * time.Hour)
		return pastTurns{turns: []pastTurn{{event: event, document: document}}}
	}
	question := strings.Repeat("why ", historyDetailLength) + "which branch?"
	known := recollection{
		sessionsKnown: true,
		sessions:      []agentsessions.Session{{ID: "abc", Name: "storefront-1", Status: agentsessions.StatusBlocked, Limited: true}},
		conversation:  longBefore(plugin.Event{Kind: eventTurn, Detail: "Started the deploy workflow."}, turnDocument{Messages: []string{"Start the deploy workflow."}}),
		earlierTurns: longBefore(plugin.Event{Kind: eventFailed, Detail: "not logged in"}, turnDocument{WokenBy: []wakingEvent{
			{Kind: agentsessions.EventSessionReply, Summary: "storefront-1: a question", Detail: question},
		}}),
		sessionHistories: []recalledSession{{key: "claude/abc", history: recalledHistory{events: append([]plugin.Event{asked}, history...)}}},
	}

	prompt := freshPromptFor(now, nil, nil, 0, []todo{open}, known)

	session := lineContaining(t, prompt, "abc | storefront-1")
	if !strings.Contains(session, "blocked") || !strings.Contains(session, "limited") {
		t.Fatalf("session line = %q", session)
	}
	for _, expected := range []string{
		open.Detail, asked.Detail, history[len(history)-1].Summary, "search_events has it",
		"Start the deploy workflow.", "Started the deploy workflow.", question,
	} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("prompt lacks %q", expected)
		}
	}
	if strings.Contains(prompt, history[0].Summary) || len(prompt) > historyLength+historyDetailLength*2+len(question) {
		t.Fatalf("prompt is %d characters and keeps the oldest: %v", len(prompt), strings.Contains(prompt, history[0].Summary))
	}
}

func TestAFreshTurnIsGivenOnceAMessageThatNoTurnFinished(t *testing.T) {
	live := startOperatorWithHistory(t)
	message := func(text string, age time.Duration) plugin.Event {
		return plugin.Event{Board: pluginName, Kind: eventMessage, Actor: agentsessions.ActorPerson, Summary: text, Detail: text, Time: time.Now().Add(-age)}
	}
	answered := message("Close the old branch.", 3*time.Hour)
	turnWithoutRecord := plugin.Event{Board: pluginName, Kind: eventTurn, Summary: "Closed it.", Detail: "Closed it.", Time: time.Now().Add(-2 * time.Hour)}
	lost := message("Start the deploy workflow.", time.Hour)
	live.publish(answered, turnWithoutRecord, lost)
	live.waitUntilSaved(lost.Detail)

	live.wakeWith(pullrequests.EventCIFailed)
	first := live.nextPrompt()
	live.waitForEvent(eventTurn)
	live.wakeWith(pullrequests.EventApproved)
	second := live.nextPrompt()

	_, unfinished, found := strings.Cut(first, unfinishedHeading)
	if !found || !strings.Contains(unfinished, lost.Detail) || strings.Contains(unfinished, answered.Detail) {
		t.Fatalf("first prompt:\n%s", first)
	}
	if strings.Contains(second, unfinishedHeading) || !strings.Contains(second, lost.Detail) {
		t.Fatalf("second prompt:\n%s", second)
	}
}
