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

func TestAFreshPromptListsTheLatestTurnsThatActedOrSaidSomething(t *testing.T) {
	live := startOperatorWithHistory(t)
	age := time.Hour
	finished := func(reply string, toolUses ...ToolUse) plugin.Event {
		age -= time.Minute
		data := turnData(nil, nil, Reply{ToolUses: toolUses}, 0, nil)
		return plugin.Event{Board: pluginName, Kind: eventTurn, Summary: reply, Detail: reply, Data: data, Time: time.Now().Add(-age)}
	}
	acted := finished(idleReply+" else after enabling auto-merge.", ToolUse{Name: "enable_auto_merge"})
	told := finished("The deploy finished.")
	history := []plugin.Event{acted, told}
	for index := range earlierTurnCount * 2 {
		history = append(history, finished(fmt.Sprintf("%s (%d)", idleReply, index)))
	}
	live.publish(history...)
	live.waitUntilSaved(history[len(history)-1].Detail)

	live.wakeWith(pullrequests.EventCIFailed)
	prompt := live.nextPrompt()

	_, turns, _ := strings.Cut(prompt, "Your latest turns")
	if !strings.Contains(turns, acted.Detail) || !strings.Contains(turns, told.Detail) {
		t.Fatalf("prompt lacks a turn that acted or said something:\n%s", prompt)
	}
	if strings.Contains(prompt, history[len(history)-1].Detail) || strings.Contains(prompt, "Earlier turns are not listed") {
		t.Fatalf("prompt counts the idle turns:\n%s", prompt)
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
	failedWith := func(age time.Duration, followed bool, summary, detail string) pastTurn {
		return pastTurn{
			event:    plugin.Event{Kind: eventFailed, Detail: "not logged in", Time: now.Add(-age)},
			followed: followed,
			document: turnDocument{WokenBy: []wakingEvent{{Time: now.Add(-age), Kind: agentsessions.EventSessionReply, Summary: summary, Detail: detail}}},
		}
	}
	question := strings.Repeat("why ", historyDetailLength) + "which branch?"
	known := recollection{
		sessionsKnown: true,
		sessions:      []agentsessions.Session{{ID: "abc", Name: "storefront-1", Status: agentsessions.StatusBlocked, Limited: true}},
		conversation:  longBefore(plugin.Event{Kind: eventTurn, Detail: "Started the deploy workflow."}, turnDocument{Messages: []string{"Start the deploy workflow."}}),
		earlierTurns: pastTurns{turns: []pastTurn{
			failedWith(72*time.Hour, false, "a: the oldest failure", strings.Repeat("y", historyLength*3/4)),
			failedWith(48*time.Hour, true, "b: a failure since followed", "the detail of the followed failure"),
			failedWith(24*time.Hour, false, "storefront-1: a question", question+strings.Repeat("z", historyLength/2)),
		}},
		sessionHistories: []recalledSession{{key: "claude/abc", history: recalledHistory{events: append([]plugin.Event{asked}, history...)}}},
	}

	prompt := freshPromptFor(now, nil, nil, 0, []todo{open}, known)

	session := lineContaining(t, prompt, "abc | storefront-1")
	if !strings.Contains(session, "blocked") || !strings.Contains(session, "limited") {
		t.Fatalf("session line = %q", session)
	}
	for _, expected := range []string{
		open.Detail, asked.Detail, history[len(history)-1].Summary, "search_events has it",
		"Start the deploy workflow.", "Started the deploy workflow.", question, "b: a failure since followed",
	} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("prompt lacks %q", expected)
		}
	}
	if strings.Contains(prompt, "the detail of the followed failure") || strings.Contains(prompt, "yyyy") {
		t.Fatal("prompt keeps the detail of a followed failure or of the oldest one past the limit")
	}
	if strings.Contains(prompt, history[0].Summary) || len(prompt) > 2*historyLength {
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
	lost := message(fmt.Sprintf("Ask %s to rebase #%d.", listedSession.Name, live.tidy.Number), time.Hour)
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
	for _, expected := range []string{`"title":"` + live.tidy.Title + `"`, listedSession.Name + " (ID " + listedSession.ID + ")"} {
		if !strings.Contains(first, expected) {
			t.Fatalf("first prompt lacks %q, which the unfinished message names:\n%s", expected, first)
		}
	}
	if strings.Contains(second, unfinishedHeading) || !strings.Contains(second, lost.Detail) {
		t.Fatalf("second prompt:\n%s", second)
	}
}

func TestARequestWhoseTurnFailedIsCarriedToTheTurnThatFinishesIt(t *testing.T) {
	live := startOperatorWithHistory(t)
	said := "Start the deploy workflow."
	acted := ToolUse{Name: "enable_auto_merge", Input: `{"url":"the one it changed"}`}
	lookedUp := ToolUse{Name: "pull_request_conversation", Input: `{"url":"the one it read"}`}
	live.provider.setToolUses(acted, lookedUp)
	live.provider.setOutcome("", errors.New("claude is not logged in"))
	live.showOperator()
	live.say(said)
	live.nextPrompt()
	live.waitForEvent(eventFailed)
	live.provider.setToolUses()
	turnAfter := func(reply string) string {
		live.provider.setOutcome(reply, nil)
		live.wakeWith(pullrequests.EventCIFailed)
		prompt := live.nextPrompt()
		live.waitForEvent(eventTurn)
		return prompt
	}

	carried := turnAfter("Started it.")
	for range earlierTurnCount + 1 {
		turnAfter("Checked CI.")
	}
	later := turnAfter("Checked CI.")

	_, unfinished, found := strings.Cut(carried, unfinishedHeading)
	if !found || !strings.Contains(unfinished, said) || !strings.Contains(unfinished, acted.Input) || strings.Count(carried, acted.Input) != 2 || strings.Contains(carried, lookedUp.Input) {
		t.Fatalf("the turn after the failure:\n%s", carried)
	}
	if !strings.Contains(later, said+"\n  You answered: Started it.") || strings.Count(later, said) != 1 || strings.Contains(later, unfinishedHeading) || strings.Contains(later, "the turn failed") {
		t.Fatalf("a later turn:\n%s", later)
	}
}

func TestASessionQuestionWhoseTurnFailedIsSummarizedOnceALaterTurnFinishes(t *testing.T) {
	live := startOperatorWithHistory(t)
	question := plugin.Event{Board: agentsessions.BoardName, RowKey: "fake_sessions/abc", Kind: agentsessions.EventSessionReply, Summary: "storefront-fix asks", Detail: "Should the old column be dropped?"}
	live.provider.setOutcome("", errors.New("claude is not logged in"))
	live.publish(question)
	live.nextPrompt()
	live.waitForEvent(eventFailed)
	live.provider.setOutcome("Noted.", nil)
	live.showOperator()
	live.say("Keep the old API.")
	live.nextPrompt()
	live.waitForEvent(eventTurn)

	live.wakeWith(pullrequests.EventCIFailed)
	prompt := live.nextPrompt()

	_, turns, found := strings.Cut(prompt, "Your latest turns")
	if !found || !strings.Contains(turns, followedNote) || strings.Contains(turns, "        "+question.Detail) {
		t.Fatalf("prompt:\n%s", prompt)
	}
}

func TestARequestThatFailedThreeTimesIsNotHandedOverAgain(t *testing.T) {
	live := startOperatorWithHistory(t)
	said := "Start the deploy workflow."
	live.provider.setOutcome("", &UsageLimitError{Provider: "claude"})
	live.showOperator()
	live.say(said)
	live.nextPrompt()
	live.waitForEvent(eventFailed)
	live.provider.setOutcome("", errors.New("the prompt is too long"))
	var prompts []string
	for range failedTurnsBeforeGivingUp + 1 {
		live.wakeWith(pullrequests.EventCIFailed)
		prompts = append(prompts, live.nextPrompt())
		live.waitForEvent(eventFailed)
	}

	last, givenUp := prompts[failedTurnsBeforeGivingUp-1], prompts[failedTurnsBeforeGivingUp]
	if !strings.Contains(last, unfinishedHeading) || strings.Contains(last, givenUpHeading) {
		t.Fatalf("the turn after two failures and a usage limit:\n%s", last)
	}
	if strings.Contains(givenUp, unfinishedHeading) || !strings.Contains(givenUp, givenUpHeading) || strings.Count(givenUp, said) != 1 {
		t.Fatalf("the turn after three failures:\n%s", givenUp)
	}
}
