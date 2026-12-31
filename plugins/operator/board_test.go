package operator

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
	"github.com/ghmeier/operator/plugins/agentsessions"
	"github.com/ghmeier/operator/plugins/pullrequests"
	"github.com/ghmeier/operator/plugins/pullrequests/pullrequeststest"
)

type liveOperator struct {
	t        *testing.T
	provider *fakeProvider
	observed *plugintest.ObservedModel
	program  *tea.Program
	client   *plugintest.ToolClient
	publish  func(events ...plugin.Event)
	seen     <-chan plugin.Event
	signIn   pullrequests.PullRequest
	tidy     pullrequests.PullRequest
}

func startOperator(t *testing.T, operatorSettings string, extras ...plugin.Plugin) *liveOperator {
	t.Helper()
	return startOperatorWithPlugins(t, operatorSettings, nil, extras...)
}

func startOperatorWithPlugins(t *testing.T, operatorSettings string, registeredNames []string, extras ...plugin.Plugin) *liveOperator {
	t.Helper()
	return startOperatorSavingTodosIn(t, t.TempDir(), operatorSettings, registeredNames, extras...)
}

func startOperatorSavingTodosIn(t *testing.T, stateHome, operatorSettings string, registeredNames []string, extras ...plugin.Plugin) *liveOperator {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", stateHome)
	original := settleDelay
	settleDelay = time.Millisecond
	t.Cleanup(func() { settleDelay = original })
	provider := newFakeProvider()
	registerFake(t, provider)
	source := pullrequests.Repository{Owner: "acme", Name: "storefront"}
	updated := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	signIn := pullrequests.PullRequest{Repository: source, Number: 1, Title: "Add the sign-in form", URL: "https://example.test/pull/1", Author: "viewer", UpdatedAt: updated}
	tidy := pullrequests.PullRequest{Repository: source, Number: 2, Title: "Tidy the build scripts", URL: "https://example.test/pull/2", Author: "viewer", UpdatedAt: updated.Add(-time.Hour)}
	pullRequestProvider := &pullrequeststest.Provider{Source: source, Open: []pullrequests.PullRequest{signIn, tidy}}
	publisher := &publisherPlugin{}
	names := []string{`"` + pullrequests.BoardName + `"`, `"operator"`, `"publisher"`}
	for _, name := range registeredNames {
		names = append(names, fmt.Sprintf("%q", name))
	}
	for _, extra := range extras {
		names = append(names, fmt.Sprintf("%q", extra.Name()))
	}
	text := fmt.Sprintf("plugins = [%s]\n[pull_requests]\nprovider = %q\n[operator]\nprovider = \"fake\"\n%s[mcp]\naddress = %q\n",
		strings.Join(names, ", "), pullrequeststest.Register(t, pullRequestProvider), operatorSettings, plugintest.FreeAddress(t))
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), append(append(plugin.Registered(), publisher), extras...))
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	observed := plugintest.Observe(model)
	live := &liveOperator{t: t, provider: provider, observed: observed, publish: publisher.host.Publish, seen: publisher.seen, signIn: signIn, tidy: tidy}
	t.Cleanup(model.ServeTools())
	live.program = plugintest.RunProgram(t, observed)
	live.program.Send(tea.WindowSizeMsg{Width: 400, Height: 30})
	live.client = plugintest.ConnectTools(t, host.ToolServerURL())
	live.waitFor(signIn.Title)
	return live
}

func (live *liveOperator) press(keys ...string) {
	for _, key := range keys {
		live.program.Send(plugintest.KeyMessage(key))
	}
}

func (live *liveOperator) waitFor(text string) {
	live.t.Helper()
	live.observed.WaitForScreen(live.t, text)
}

func (live *liveOperator) waitUntilGone(text string) {
	live.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for strings.Contains(live.observed.Screen(), text) {
		if time.Now().After(deadline) {
			live.t.Fatalf("the screen still showed %q:\n%s", text, live.observed.Screen())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (live *liveOperator) showOperator() {
	live.press("tab")
	live.waitFor(todoHeader)
	live.waitFor("Message the operator agent")
}

func (live *liveOperator) focusTodos() {
	live.press("right")
}

func (live *liveOperator) showPullRequests() {
	live.press("shift+tab")
	live.waitFor(live.signIn.Title)
}

func (live *liveOperator) wakeWith(kind string) plugin.Event {
	event := plugin.Event{Board: pullrequests.BoardName, RowKey: live.signIn.URL, Kind: kind, Summary: "storefront #1: " + kind}
	live.publish(event)
	return event
}

func (live *liveOperator) waitForEvent(kind string) plugin.Event {
	live.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case seen := <-live.seen:
			if seen.Kind == kind {
				return seen
			}
		case <-deadline:
			live.t.Fatalf("no %s event", kind)
			return plugin.Event{}
		}
	}
}

func (live *liveOperator) nextPrompt() string {
	live.t.Helper()
	select {
	case prompt := <-live.provider.prompts:
		return prompt
	case <-time.After(5 * time.Second):
		live.t.Fatal("no turn started")
		return ""
	}
}

func (live *liveOperator) addTodo(title, detail string) (string, bool) {
	live.t.Helper()
	return live.client.Call(live.t, "add_todo", map[string]any{"title": title, "detail": detail, "pull_request": live.signIn.URL})
}

func (live *liveOperator) resolveTodo(id, reason string) (string, bool) {
	live.t.Helper()
	return live.client.Call(live.t, "resolve_todo", map[string]any{"id": id, "reason": reason})
}

func addedTodoID(t *testing.T, text string) string {
	t.Helper()
	var added struct{ ID string }
	if err := json.Unmarshal([]byte(text), &added); err != nil {
		t.Fatal(err)
	}
	return added.ID
}

const todoHeader = "To-do"

const pausedRowText = "Press p to resume"

func (live *liveOperator) say(text string) {
	live.press("enter")
	for _, character := range text {
		live.press(string(character))
	}
	live.press("enter")
	live.press("esc")
}

var actingToolUse = ToolUse{Name: "enable_auto_merge", Input: `{"pull_request":"https://example.test/pull/1"}`}

var readOnlyToolUse = ToolUse{Name: "list_pull_requests"}

func TestMessageTypedInTheChatStartsATurnAtOnceEvenWhenTheHourlyCapIsReached(t *testing.T) {
	live := startOperator(t, "max_turns_per_hour = 1\n")
	live.showOperator()
	live.wakeWith(pullrequests.EventCIFailed)
	live.nextPrompt()
	live.wakeWith(pullrequests.EventApproved)
	live.waitForEvent(eventPaused)

	live.say("Check the sign-in form again.")

	prompt := live.nextPrompt()
	if !strings.Contains(prompt, "The user says:\nCheck the sign-in form again.") {
		t.Fatalf("prompt = %q", prompt)
	}
	if !strings.Contains(prompt, pullrequests.EventApproved) {
		t.Fatalf("prompt leaves out the queued event: %q", prompt)
	}
}

func TestEnterInTheChatStartsTypingWithoutSendingAndLettersBeforeItAreNotTyped(t *testing.T) {
	live := startOperator(t, "")
	live.showOperator()
	live.press("z", "x", "y")
	live.waitFor("Message the operator agent")
	if screen := live.observed.Screen(); strings.Contains(screen, "> zxy") {
		t.Fatalf("the input took the letters:\n%s", screen)
	}

	live.press("enter")

	live.waitFor("enter send")
	live.assertNoTurn()
}

func TestTypedTextIsSentWhenEnterIsPressedAndTheChatKeepsTyping(t *testing.T) {
	live := startOperator(t, "")
	live.showOperator()
	live.press("enter", "h", "i")

	live.press("enter")

	if prompt := live.nextPrompt(); !strings.Contains(prompt, "hi") {
		t.Fatalf("prompt = %q", prompt)
	}
	live.waitFor("enter send")
}

func TestEscapeWhileTypingStopsTypingAndKeepsTheDraftUnsent(t *testing.T) {
	live := startOperator(t, "")
	live.showOperator()
	live.press("enter", "d", "r", "a", "f", "t")

	live.press("esc")

	live.waitFor("enter message")
	live.waitFor("> draft")
	live.assertNoTurn()
}

func TestBlankMessageInTheChatSendsNothing(t *testing.T) {
	live := startOperator(t, "")
	live.showOperator()

	live.say("   ")

	live.assertNoTurn()
}

func TestChatShowsTheMessageTheReplyAndTheActionsButNotTheReads(t *testing.T) {
	live := startOperator(t, "")
	live.provider.setOutcome("Turned on auto-merge for storefront #1.", nil)
	live.provider.setToolUses(readOnlyToolUse, actingToolUse)
	live.showOperator()

	live.say("Merge the sign-in form when it is green.")

	live.waitFor("Turned on auto-merge for storefront #1.")
	screen := live.observed.Screen()
	for _, shown := range []string{"You · ", "Operator · ", "Merge the sign-in form when it is green.", actingToolUse.Name, actingToolUse.Input} {
		if !strings.Contains(screen, shown) {
			t.Fatalf("the chat lacks %q:\n%s", shown, screen)
		}
	}
	if strings.Contains(screen, readOnlyToolUse.Name) {
		t.Fatalf("the chat shows a read-only tool:\n%s", screen)
	}
}

func TestChatLeavesOutATurnThatOnlyFoundNothingToDoAfterEvents(t *testing.T) {
	live := startOperator(t, "")
	live.provider.release = make(chan struct{})
	live.provider.setOutcome("Nothing to do.", nil)
	live.showOperator()
	live.wakeWith(pullrequests.EventCIFailed)
	live.nextPrompt()
	live.provider.release <- struct{}{}
	live.say("What is left?")
	live.nextPrompt()
	live.provider.setOutcome("Only the review.", nil)
	live.provider.release <- struct{}{}

	live.waitFor("Only the review.")

	if screen := live.observed.Screen(); strings.Contains(screen, "Nothing to do") || strings.Count(screen, "Operator · ") != 1 {
		t.Fatalf("the chat shows the idle turn:\n%s", screen)
	}
}

func TestChatShowsATurnWokenByEventsThatActed(t *testing.T) {
	live := startOperator(t, "")
	live.provider.setOutcome("Nothing to do", nil)
	live.provider.setToolUses(actingToolUse)
	live.showOperator()

	live.wakeWith(pullrequests.EventApproved)

	live.waitFor(actingToolUse.Name)
	live.waitFor("Operator · ")
}

func TestChatMarksAToolUseThatFailed(t *testing.T) {
	live := startOperator(t, "")
	failed := actingToolUse
	failed.Failed = true
	live.provider.setToolUses(failed)
	live.showOperator()

	live.say("Merge it.")

	live.waitFor(failed.Name)
	live.waitFor("— failed")
}

func TestChatShowsAFailedTurnWithItsError(t *testing.T) {
	live := startOperator(t, "")
	live.provider.setOutcome("", errors.New("claude is not logged in"))
	live.showOperator()

	live.say("Hello?")

	live.waitFor("Failed: claude is not logged in")
}

func TestChatShowsAMessageAsWaitingWhileWakingIsPaused(t *testing.T) {
	live := startOperator(t, "")
	live.showOperator()
	live.focusTodos()
	live.press("p")
	live.waitFor(pausedRowText)
	live.press("h")

	live.say("Look at the failing build.")

	live.waitFor("You · waiting")
	live.waitFor("Paused: messages wait until you resume")
	live.assertNoTurn()
}

func TestOperatorTabShowsTheChatInputBesideTheTodos(t *testing.T) {
	live := startOperator(t, "")
	live.addTodo("Decide on the retarget", "Retarget or keep it on main?")

	live.showOperator()
	live.waitFor("Decide on the retarget")

	screen := live.observed.Screen()
	titles := lineContaining(t, screen, "To-dos")
	header := lineContaining(t, screen, todoHeader)
	if !strings.Contains(titles, "Chat") || strings.Index(titles, "Chat") > strings.Index(titles, "To-dos") {
		t.Errorf("the chat does not sit left of the to-dos: %q", titles)
	}
	if separator := strings.Index(header, "│"); separator < 0 || separator > strings.Index(header, todoHeader) {
		t.Errorf("the to-dos header is not right of the chat: %q", header)
	}
	if !strings.Contains(screen, "> Message the operator agent") {
		t.Errorf("the chat input is not drawn:\n%s", screen)
	}
}

func TestTodoTitleLongerThanThePaneWrapsInsteadOfBeingCut(t *testing.T) {
	live := startOperator(t, "")
	live.addTodo(strings.Repeat("The migration has to run before the deploy. ", 8)+"Run it now.", "Steps.")

	live.showOperator()

	live.waitFor("now.")
}

func lineContaining(t *testing.T, screen, text string) string {
	t.Helper()
	for line := range strings.SplitSeq(screen, "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	t.Fatalf("no line shows %q:\n%s", text, screen)
	return ""
}

func TestPausingKeepsEventsQueuedAndResumingRunsOneTurnWithAllOfThem(t *testing.T) {
	live := startOperator(t, "")
	live.showOperator()
	live.focusTodos()
	live.press("p")
	live.waitFor(pausedRowText)
	first := live.wakeWith(pullrequests.EventCIFailed)
	second := live.wakeWith(pullrequests.EventConflict)

	live.assertNoTurn()
	live.press("p")

	prompt := live.nextPrompt()
	if !strings.Contains(prompt, first.Summary) || !strings.Contains(prompt, second.Summary) {
		t.Fatalf("prompt = %q", prompt)
	}
	live.waitUntilGone(pausedRowText)
}

func TestAddTodoShowsARowAndAMarkOnThePullRequestAndResolveTodoDropsBoth(t *testing.T) {
	live := startOperator(t, "")

	text, failed := live.addTodo("Run the backfill", "Run it after the deploy finishes.")

	if failed || !strings.Contains(text, "\"added\":true") {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
	live.waitFor(todoMark)
	live.showOperator()
	live.waitFor("Run the backfill")
	if screen := live.observed.Screen(); !strings.Contains(screen, live.signIn.Label()) {
		t.Fatalf("screen = %s", screen)
	}

	text, failed = live.resolveTodo(addedTodoID(t, text), "The backfill ran.")

	if failed || !strings.Contains(text, "\"resolved\":true") {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
	live.waitUntilGone("Run the backfill")
	live.showPullRequests()
	live.waitUntilGone(todoMark)
}

func (live *liveOperator) departedPullRequest(change func(*pullrequests.PullRequest)) pullrequests.Row {
	pullRequest := live.signIn
	pullRequest.Number = 9
	pullRequest.Title = "Remove the old checkout"
	pullRequest.URL = "https://example.test/pull/9"
	if change != nil {
		change(&pullRequest)
	}
	return pullrequests.Row{PullRequest: pullRequest, Viewer: "viewer"}
}

func (live *liveOperator) publishAbout(row pullrequests.Row, kind string) {
	live.publish(plugin.Event{Board: pullrequests.BoardName, RowKey: row.Key(), Kind: kind, Summary: row.PullRequest.Title + ": " + kind, Row: row})
}

func (live *liveOperator) assertNoTurn() {
	live.t.Helper()
	select {
	case prompt := <-live.provider.prompts:
		live.t.Fatalf("a turn started: %q", prompt)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestMergedPullRequestOfTheTiersWakesTheOperatorAfterItLeftTheBoard(t *testing.T) {
	live := startOperator(t, "")
	merged := live.departedPullRequest(nil)

	live.publishAbout(merged, pullrequests.EventMerged)

	prompt := live.nextPrompt()
	if !strings.Contains(prompt, pullrequests.EventMerged+" "+merged.PullRequest.Title) {
		t.Fatalf("prompt = %q", prompt)
	}

	live.publishAbout(merged, pullrequests.EventLeft)

	live.assertNoTurn()
}

func TestMergedPullRequestOutsideTheTiersDoesNotWakeTheOperator(t *testing.T) {
	live := startOperator(t, "")
	merged := live.departedPullRequest(func(pullRequest *pullrequests.PullRequest) { pullRequest.Author = "someone-else" })

	live.publishAbout(merged, pullrequests.EventMerged)

	live.assertNoTurn()
}

func TestAddTodoWithTheIdOfAnOpenTodoUpdatesItInsteadOfAddingARow(t *testing.T) {
	live := startOperator(t, "")
	text, _ := live.client.Call(t, "add_todo", map[string]any{"title": "Answer the question", "detail": "First wording.", "assignee": assignedToOperator, "pull_request": live.signIn.URL})
	id := addedTodoID(t, text)

	text, failed := live.client.Call(t, "add_todo", map[string]any{"id": id, "title": "Answer the question today", "detail": "Second wording."})

	if failed || !strings.Contains(text, "\"updated\":true") {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
	live.showOperator()
	live.focusTodos()
	live.waitFor("Answer the question today")
	if row := lineContaining(t, live.observed.Screen(), "Answer the question today"); !strings.Contains(row, assignedToOperator) || !strings.Contains(row, live.signIn.Label()) {
		t.Errorf("the update lost the assignee or the pull request: %q", row)
	}
	if screen := live.observed.Screen(); strings.Count(screen, "Answer the question") != 1 {
		t.Fatalf("screen = %s", screen)
	}
	live.press("enter")
	live.waitFor("Second wording.")
	live.waitFor(live.signIn.URL)
}

func TestTodosAreLoadedByANewOperatorThatSharesTheStateDirectory(t *testing.T) {
	stateHome := t.TempDir()
	t.Run("earlier run", func(t *testing.T) {
		first := startOperatorSavingTodosIn(t, stateHome, "", nil)
		first.addTodo("Turn off the feature flag", "After the release.")
		first.client.Call(t, "add_todo", map[string]any{"title": "Hold the merge", "detail": "Until Monday.", "assignee": assignedToOperator})
	})

	second := startOperatorSavingTodosIn(t, stateHome, "", nil)
	second.showOperator()

	second.waitFor("Turn off the feature flag")
	second.waitFor("Hold the merge")
	for title, assigned := range map[string]string{"Turn off the feature flag": agentsessions.ActorPerson, "Hold the merge": assignedToOperator} {
		if row := lineContaining(t, second.observed.Screen(), title); !strings.Contains(row, assigned) {
			t.Errorf("%q is not assigned to %s: %q", title, assigned, row)
		}
	}
	second.showPullRequests()
	second.waitFor(todoMark)
}

func TestTheIdOfAResolvedTodoIsNotGivenAgainAfterARestart(t *testing.T) {
	stateHome := t.TempDir()
	var resolved string
	t.Run("earlier run", func(t *testing.T) {
		first := startOperatorSavingTodosIn(t, stateHome, "", nil)
		text, _ := first.addTodo("Run the backfill", "After the deploy.")
		resolved = addedTodoID(t, text)
		first.resolveTodo(resolved, "The backfill ran.")
	})

	second := startOperatorSavingTodosIn(t, stateHome, "", nil)
	text, failed := second.addTodo("Turn off the feature flag", "After the release.")

	if added := addedTodoID(t, text); failed || added == resolved {
		t.Fatalf("added = %q, resolved = %q, failed = %v", added, resolved, failed)
	}
}

func TestMarkingATodoDoneRemovesItAndPublishesAnEventWithItsTitleThatWakesTheOperator(t *testing.T) {
	live := startOperator(t, "")
	detail := "Watch the deploy."
	live.addTodo("Tell me when the release is in production", detail)
	if added := live.waitForEvent(eventTodo); added.Detail != detail {
		t.Fatalf("added = %+v", added)
	}
	live.showOperator()
	live.focusTodos()
	live.waitFor("Tell me when the release")

	live.press("x")

	live.waitUntilGone("Tell me when the release")
	live.waitForEvent(eventTodoDone)
	if prompt := live.nextPrompt(); !strings.Contains(prompt, eventTodoDone+" Tell me when the release is in production\n    "+detail) {
		t.Fatalf("prompt = %q", prompt)
	}
}

type fakeSessions []agentsessions.Session

func (sessions fakeSessions) Sessions() ([]agentsessions.Session, error) { return sessions, nil }

func (fakeSessions) Send(agentsessions.Session, string) error { return nil }

func (fakeSessions) StartCommand(string, string) []string { return nil }

var listedSession = agentsessions.Session{Provider: "fake_sessions", ID: "abc", Name: "storefront-fix", Status: agentsessions.StatusIdle}

var registerFakeSessions = sync.OnceFunc(func() {
	agentsessions.RegisterProvider(listedSession.Provider, func(agentsessions.ProviderSettings) (agentsessions.Provider, error) {
		return fakeSessions{listedSession}, nil
	})
})

func TestATodoAssignedToASessionIsNamedForItBelowTheUsersAndRemovingItIsNotReportedAsWorkDone(t *testing.T) {
	registerFakeSessions()
	live := startOperatorWithPlugins(t, "[agent_sessions]\nproviders = [\""+listedSession.Provider+"\"]\n", []string{agentsessions.BoardName})
	live.addTodo("Run the backfill", "After the deploy.")
	eventually(t, "the session was never listed", func() bool {
		_, failed := live.client.Call(t, "add_todo", map[string]any{"title": "Rebase the branch", "detail": "Onto main.", "assignee": listedSession.ID})
		return !failed
	})
	live.showOperator()
	live.focusTodos()
	live.waitFor("Rebase the branch")
	screen := live.observed.Screen()
	if row := lineContaining(t, screen, "Rebase the branch"); !strings.Contains(row, listedSession.Name) {
		t.Errorf("the row does not name the session: %q", row)
	}
	if strings.Index(screen, "Run the backfill") > strings.Index(screen, "Rebase the branch") {
		t.Errorf("the user's to-do is not first:\n%s", screen)
	}

	live.press("down")
	live.press("x")

	done := live.waitForEvent(eventTodoDone)
	if !strings.Contains(done.Summary, "not reported as done") || !strings.Contains(done.Summary, "session "+listedSession.Name) {
		t.Fatalf("summary = %q", done.Summary)
	}
}

func TestEnterOnATodoShowsItsDetailAndItsPullRequest(t *testing.T) {
	live := startOperator(t, "")
	live.addTodo("Decide on the retarget", "Retarget it onto the release branch, or keep it on main?")
	live.showOperator()
	live.focusTodos()
	live.waitFor("Decide on the retarget")

	live.press("enter")

	live.waitFor("keep it on main?")
	live.waitFor(live.signIn.URL)
	live.waitFor("Assigned to " + agentsessions.ActorPerson)
	live.waitFor("Raised at")
}

func TestWOnAPullRequestShowsEveryTodoOfItAndIsNotOfferedWithoutOne(t *testing.T) {
	live := startOperator(t, "")
	live.client.Call(t, "add_todo", map[string]any{"title": "Hold the merge", "detail": "Until Monday.", "assignee": assignedToOperator, "pull_request": live.signIn.URL})
	live.press("w")
	live.showOperator()
	if screen := live.observed.Screen(); strings.Contains(screen, "operator to-dos") || strings.Contains(screen, live.signIn.URL) {
		t.Fatalf("screen = %s", screen)
	}
	live.showPullRequests()
	if screen := live.observed.Screen(); strings.Contains(screen, todoMark) {
		t.Fatalf("the operator's to-do marks its pull request:\n%s", screen)
	}
	live.addTodo("Run the backfill", "Run it after the deploy.")
	live.addTodo("Check the dashboards", "Look at the error rate for an hour.")
	live.waitFor(todoMark)
	live.waitFor("operator to-dos")

	live.press("w")

	live.waitFor("Run it after the deploy.")
	live.waitFor("Look at the error rate")
	live.waitFor(live.signIn.URL)
}

func TestMessageOperatorKeyOnATodoOpensTheEditorWithTheTodoAndItsPullRequest(t *testing.T) {
	live := startOperator(t, "")
	opened := editorSaves(t, "")
	live.addTodo("Decide on the retarget", "Retarget or keep it?")
	live.showOperator()
	live.focusTodos()
	live.waitFor("Decide on the retarget")

	live.press("C")

	live.waitFor("Nothing sent")
	if expected := "About to-do t1: Decide on the retarget\n" + live.signIn.MessagePrefill(); len(*opened) != 1 || (*opened)[0] != expected {
		t.Fatalf("the editor opened with %q, want %q", *opened, expected)
	}
}

func TestAddTodoNamingAnUnknownPullRequestOrSessionIsAToolError(t *testing.T) {
	for field, unknown := range map[string]string{"pull_request": "https://example.test/pull/99", "assignee": "no-such-session"} {
		t.Run(field, func(t *testing.T) {
			live := startOperator(t, "")

			text, failed := live.client.Call(t, "add_todo", map[string]any{"title": "Look at it", "detail": "Details.", field: unknown})

			if !failed || !strings.Contains(text, unknown) {
				t.Fatalf("text = %q, failed = %v", text, failed)
			}
			live.showOperator()
			if strings.Contains(live.observed.Screen(), "Look at it") {
				t.Fatalf("screen = %s", live.observed.Screen())
			}
		})
	}
}

func TestEventAboutAPullRequestWakesTheOperatorOnlyInsideItsTiers(t *testing.T) {
	live := startOperator(t, "tiers = [\"my_awaiting_review\"]\n")

	event := live.wakeWith(pullrequests.EventCIFailed)

	if prompt := live.nextPrompt(); !strings.Contains(prompt, event.Summary) {
		t.Fatalf("prompt = %q", prompt)
	}

	live.publishAbout(live.departedPullRequest(func(pullRequest *pullrequests.PullRequest) { pullRequest.IsDraft = true }), pullrequests.EventCIFailed)

	live.assertNoTurn()
}

func TestEventAboutAPullRequestThatLeftTheBoardIsDroppedButASessionReplyStillWakes(t *testing.T) {
	live := startOperator(t, "")
	gone := plugin.Event{Board: pullrequests.BoardName, RowKey: "https://example.test/pull/99", Kind: pullrequests.EventApproved, Summary: "storefront #99: approved"}
	reply := replyEvent("storefront-1: Fixed the test.")

	live.publish(gone)
	live.publish(reply)

	prompt := live.nextPrompt()
	if !strings.Contains(prompt, reply.Summary) || strings.Contains(prompt, gone.Summary) {
		t.Fatalf("prompt = %q", prompt)
	}
}

func TestAddTodoForAPullRequestOutsideTheOperatorsTiersIsAToolError(t *testing.T) {
	live := startOperator(t, "tiers = [\"my_drafts\"]\n")

	text, failed := live.addTodo("Merge it", "Approved and CI passed.")

	if !failed || !strings.Contains(text, "[operator] tiers") || !strings.Contains(text, "storefront #1") {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
}
