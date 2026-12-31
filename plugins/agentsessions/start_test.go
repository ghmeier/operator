package agentsessions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentplans"
	"github.com/ghmeier/operator/plugins/agentplans/agentplanstest"
	"github.com/ghmeier/operator/plugins/pullrequests"
	"github.com/ghmeier/operator/plugins/requests"
)

type windowCommands struct {
	mutex   sync.Mutex
	ran     [][]string
	failure error
	gate    chan struct{}
}

func (commands *windowCommands) all() [][]string {
	commands.mutex.Lock()
	defer commands.mutex.Unlock()
	return append([][]string(nil), commands.ran...)
}

func (commands *windowCommands) failWith(failure error) {
	commands.mutex.Lock()
	defer commands.mutex.Unlock()
	commands.failure = failure
}

func recordWindowCommands(t *testing.T) *windowCommands {
	t.Helper()
	commands := &windowCommands{}
	original := shell.Run
	t.Cleanup(func() { shell.Run = original })
	shell.Run = func(arguments ...string) ([]byte, error) {
		commands.mutex.Lock()
		commands.ran = append(commands.ran, arguments)
		failure := commands.failure
		commands.mutex.Unlock()
		if commands.gate != nil {
			<-commands.gate
		}
		return nil, failure
	}
	return commands
}

type movableClock struct {
	mutex   sync.Mutex
	current time.Time
}

func (clock *movableClock) now() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	return clock.current
}

func (clock *movableClock) advance(duration time.Duration) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.current = clock.current.Add(duration)
}

func newMovableClock() *movableClock {
	return &movableClock{current: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
}

func startFixture(t *testing.T) (boardFixture, string) {
	t.Helper()
	fixture := newBoardFixture()
	fixture.signIn.Author = "viewer"
	fixture.cloneRoot = t.TempDir()
	fixture.windowCommand = []string{"open-window", "--cwd={directory}"}
	checkout := filepath.Join(fixture.cloneRoot, fixture.source.Name)
	if err := os.Mkdir(checkout, 0o755); err != nil {
		t.Fatal(err)
	}
	return fixture, checkout
}

func (fixture boardFixture) servedAfterLoad(t *testing.T, provider *fakeProvider) *plugintest.ToolClient {
	t.Helper()
	client := fixture.serve(t, provider)
	eventually(t, "the board to load", func() bool {
		text, _ := client.Call(t, "list_pull_requests", nil)
		return strings.Contains(text, fixture.signIn.URL) && strings.Contains(text, fixture.tidy.URL)
	})
	return client
}

func startSession(t *testing.T, client *plugintest.ToolClient, url string) (string, bool) {
	t.Helper()
	return client.Call(t, "start_session", map[string]any{"pull_request": url, "prompt": "CI failed on the lint step. Fix it."})
}

func TestStartSessionRunsTheWindowCommandInTheCheckoutWithTheProvidersCommandLine(t *testing.T) {
	fixture, checkout := startFixture(t)
	commands := recordWindowCommands(t)
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	_, failed := startSession(t, client, fixture.signIn.URL)

	name := fixture.source.Name + "-1"
	prompt := "CI failed on the lint step. Fix it.\n\nThis session was started by opr for " + fixture.signIn.URL +
		". " + answerLine(name)
	expected := []string{"open-window", "--cwd=" + checkout, "fake-agent", "--name", name, prompt}
	if ran := commands.all(); failed || len(ran) != 1 || !slices.Equal(ran[0], expected) {
		t.Fatalf("failed = %v, ran = %q, expected %q", failed, ran, expected)
	}
}

func TestStartSessionDoesNotAskForAnAnswerThatCannotReachTheToolServer(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	client := fixture.servedAfterLoad(t, &fakeProvider{remote: true})

	_, failed := startSession(t, client, fixture.signIn.URL)

	ran := commands.all()
	if failed || len(ran) != 1 || !strings.HasSuffix(ran[0][len(ran[0])-1], "started by opr for "+fixture.signIn.URL+".") {
		t.Fatalf("failed = %v, ran = %q", failed, ran)
	}
}

func TestStartSessionRefusesWithoutAWindowCommandAndRunsNothing(t *testing.T) {
	fixture, _ := startFixture(t)
	fixture.windowCommand = nil
	commands := recordWindowCommands(t)
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	text, failed := startSession(t, client, fixture.signIn.URL)

	if !failed || !strings.Contains(text, "[agent_sessions] window_command") || !strings.HasSuffix(text, "; no session was started") || len(commands.all()) != 0 {
		t.Fatalf("text = %q, failed = %v, ran = %q", text, failed, commands.all())
	}
}

func TestStartSessionRefusesAPullRequestOutsideAgentTiersAndRunsNothing(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	text, failed := startSession(t, client, fixture.tidy.URL)

	if !failed || !strings.Contains(text, "[pull_requests] agent_tiers") || len(commands.all()) != 0 {
		t.Fatalf("text = %q, failed = %v, ran = %q", text, failed, commands.all())
	}
}

func TestStartSessionRefusesWhenALiveSessionWorksOnThePullRequestAndNamesIt(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	live := fixture.workingOn("storefront-1", fixture.signIn)
	client := fixture.servedAfterLoad(t, &fakeProvider{sessions: []Session{live}})

	text, failed := startSession(t, client, fixture.signIn.URL)

	if !failed || !strings.Contains(text, live.ID) || !strings.Contains(text, live.Name) || !strings.Contains(text, "message_session") || len(commands.all()) != 0 {
		t.Fatalf("text = %q, failed = %v, ran = %q", text, failed, commands.all())
	}
}

func TestStartSessionRefusesASecondStartWithinTenMinutesAndAllowsOneAfter(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	clock := newMovableClock()
	fixture.now = clock.now
	client := fixture.servedAfterLoad(t, &fakeProvider{})
	startSession(t, client, fixture.signIn.URL)

	clock.advance(9 * time.Minute)
	text, failed := startSession(t, client, fixture.signIn.URL)

	if !failed || !strings.Contains(text, "10:00") || len(commands.all()) != 1 {
		t.Fatalf("text = %q, failed = %v, ran = %q", text, failed, commands.all())
	}

	clock.advance(time.Minute)
	_, failed = startSession(t, client, fixture.signIn.URL)

	if failed || len(commands.all()) != 2 {
		t.Fatalf("failed = %v, ran = %q", failed, commands.all())
	}
}

func TestStartSessionRefusesASecondCallWhileTheFirstWindowIsStillOpening(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	commands.gate = make(chan struct{})
	client := fixture.servedAfterLoad(t, &fakeProvider{})
	firstFinished := make(chan bool)
	go func() {
		_, failed := startSession(t, client, fixture.signIn.URL)
		firstFinished <- failed
	}()
	eventually(t, "the first window command to start", func() bool { return len(commands.all()) == 1 })

	text, failed := startSession(t, client, fixture.signIn.URL)

	close(commands.gate)
	if firstFailed := <-firstFinished; firstFailed || !failed || !strings.Contains(text, "may still be starting") || len(commands.all()) != 1 {
		t.Fatalf("first failed = %v, text = %q, failed = %v, ran = %q", firstFailed, text, failed, commands.all())
	}
}

func TestStartSessionAllowsAnotherTryWhenTheWindowCommandFailed(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	commands.failWith(errors.New("no kitty to talk to"))
	client := fixture.servedAfterLoad(t, &fakeProvider{})
	text, failed := startSession(t, client, fixture.signIn.URL)
	commands.failWith(nil)

	_, retryFailed := startSession(t, client, fixture.signIn.URL)

	if !failed || !strings.Contains(text, "no kitty to talk to") || retryFailed || len(commands.all()) != 2 {
		t.Fatalf("text = %q, failed = %v, retry failed = %v, ran = %q", text, failed, retryFailed, commands.all())
	}
}

func TestStartSessionSaysTheWindowCommandMustReturnWhenItRunsPastTheTimeLimit(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	commands.failWith(fmt.Errorf("sleep did not finish: %w", context.DeadlineExceeded))
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	text, failed := startSession(t, client, fixture.signIn.URL)

	expected := "window_command did not return within " + shell.CommandTimeout.String() + "; it must return once the window is open"
	if !failed || !strings.Contains(text, expected) {
		t.Fatalf("text = %q, failed = %v, expected it to contain %q", text, failed, expected)
	}
}

func TestStartSessionRefusesWhenTheCheckoutIsMissingAndAllowsATryOnceItExists(t *testing.T) {
	fixture, checkout := startFixture(t)
	if err := os.Remove(checkout); err != nil {
		t.Fatal(err)
	}
	commands := recordWindowCommands(t)
	client := fixture.servedAfterLoad(t, &fakeProvider{})
	text, failed := startSession(t, client, fixture.signIn.URL)
	refused := len(commands.all()) == 0
	if err := os.Mkdir(checkout, 0o755); err != nil {
		t.Fatal(err)
	}

	_, retryFailed := startSession(t, client, fixture.signIn.URL)

	if !failed || !strings.Contains(text, checkout) || !refused || retryFailed || len(commands.all()) != 1 {
		t.Fatalf("text = %q, failed = %v, retry failed = %v, ran = %q", text, failed, retryFailed, commands.all())
	}
}

func startPlanFixture(t *testing.T) (fixture boardFixture, pullRequestCheckout, planCheckout string) {
	t.Helper()
	fixture, pullRequestCheckout = startFixture(t)
	planCheckout, fixture.planSettings = agentplanstest.List(t, agentplanstest.Plan{File: samplePlan, Title: "Plan the sign-in form", Updated: "2026-11-25"})
	return fixture, pullRequestCheckout, planCheckout
}

func (fixture boardFixture) servedWithPlans(t *testing.T, provider *fakeProvider) *plugintest.ToolClient {
	t.Helper()
	client := fixture.servedAfterLoad(t, provider)
	eventually(t, "the plans board to load", func() bool {
		_, failed := client.Call(t, "read_document", map[string]any{"repository": fixture.source.Name, "file": samplePlan})
		return !failed
	})
	return client
}

func startDocumentSession(t *testing.T, client *plugintest.ToolClient, repository, file string) (string, bool) {
	t.Helper()
	return client.Call(t, "start_session", map[string]any{"repository": repository, "file": file, "prompt": "Carry out the plan."})
}

func TestStartSessionForADocumentRunsTheWindowCommandInTheDocumentsCheckoutNamedAfterIt(t *testing.T) {
	fixture, _, planCheckout := startPlanFixture(t)
	commands := recordWindowCommands(t)
	client := fixture.servedWithPlans(t, &fakeProvider{})

	_, failed := startDocumentSession(t, client, fixture.source.Name, samplePlan)

	name := fixture.source.Name + "-2026-11-25-sign-in"
	prompt := "Carry out the plan.\n\nThis session was started by opr for .apl/" + samplePlan + " in " + fixture.source.Name + ". " + answerLine(name)
	expected := []string{"open-window", "--cwd=" + planCheckout, "fake-agent", "--name", name, prompt}
	if ran := commands.all(); failed || len(ran) != 1 || !slices.Equal(ran[0], expected) {
		t.Fatalf("failed = %v, ran = %q, expected %q", failed, ran, expected)
	}
}

func TestStartSessionForADocumentRefusesWhenALiveSessionHasMentionedItAndNamesTheSession(t *testing.T) {
	fixture, _, _ := startPlanFixture(t)
	commands := recordWindowCommands(t)
	live := mentioningPlan("storefront-plan", fixture.source.Name)
	client := fixture.servedWithPlans(t, &fakeProvider{sessions: []Session{live}})

	text, failed := startDocumentSession(t, client, fixture.source.Name, samplePlan)

	if !failed || !strings.Contains(text, live.ID) || !strings.Contains(text, "message_session") || len(commands.all()) != 0 {
		t.Fatalf("text = %q, failed = %v, ran = %q", text, failed, commands.all())
	}
}

func TestStartSessionForADocumentRefusesADocumentThatIsNotOnThePlansBoard(t *testing.T) {
	fixture, _, _ := startPlanFixture(t)
	commands := recordWindowCommands(t)
	client := fixture.servedWithPlans(t, &fakeProvider{})

	text, failed := startDocumentSession(t, client, fixture.source.Name, "plan/missing.md")

	if !failed || !strings.Contains(text, "plan/missing.md") || len(commands.all()) != 0 {
		t.Fatalf("text = %q, failed = %v, ran = %q", text, failed, commands.all())
	}
}

func startRepositorySession(t *testing.T, client *plugintest.ToolClient, repository, prompt string) (string, bool) {
	t.Helper()
	return client.Call(t, "start_session", map[string]any{"repository": repository, "prompt": prompt})
}

func TestStartSessionForARepositoryRunsTheWindowCommandInTheCheckoutOfARowWithItNamedWithTheTime(t *testing.T) {
	fixture, checkout := startFixture(t)
	commands := recordWindowCommands(t)
	clock := newMovableClock()
	fixture.now = clock.now
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	_, failed := startRepositorySession(t, client, fixture.source.Name, "Look into the flaky tests.")
	upperCased, upperFailed := startRepositorySession(t, client, strings.ToUpper(fixture.source.Name), "Look into the slow tests.")
	if upperFailed {
		t.Fatalf("a name in other case was refused: %s", upperCased)
	}

	name := fixture.source.Name + "-1204-1000"
	prompt := "Look into the flaky tests.\n\nThis session was started by opr in " + fixture.source.Name + ". " + answerLine(name)
	expected := []string{"open-window", "--cwd=" + checkout, "fake-agent", "--name", name, prompt}
	if ran := commands.all(); failed || len(ran) != 2 || !slices.Equal(ran[0], expected) {
		t.Fatalf("failed = %v, ran = %q, expected %q", failed, ran, expected)
	}
}

func TestStartSessionForAnUnknownRepositoryRefusesAndListsTheRepositoriesOnTheBoards(t *testing.T) {
	fixture, _, _ := startPlanFixture(t)
	commands := recordWindowCommands(t)
	client := fixture.servedWithPlans(t, &fakeProvider{})

	text, failed := startRepositorySession(t, client, "warehouse", "Look around.")

	if !failed || !strings.Contains(text, "warehouse") || !strings.Contains(text, fixture.source.Name) || len(commands.all()) != 0 {
		t.Fatalf("text = %q, failed = %v, ran = %q", text, failed, commands.all())
	}
}

func TestStartSessionRefusesAnInputThatNamesBothAPullRequestAndARepository(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	text, failed := client.Call(t, "start_session", map[string]any{"pull_request": fixture.signIn.URL, "repository": fixture.source.Name, "prompt": "Fix it."})

	if !failed || !strings.Contains(text, "give only one of") || len(commands.all()) != 0 {
		t.Fatalf("text = %q, failed = %v, ran = %q", text, failed, commands.all())
	}
}

func TestStartSessionForARepositoryKeysTheTenMinuteRuleByThePrompt(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	fixture.now = newMovableClock().now
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	_, firstFailed := startRepositorySession(t, client, fixture.source.Name, "Look into the flaky tests.")
	_, otherFailed := startRepositorySession(t, client, fixture.source.Name, "Update the dependencies.")
	_, repeatFailed := startRepositorySession(t, client, fixture.source.Name, "Look into the flaky tests.")

	if firstFailed || otherFailed || !repeatFailed || len(commands.all()) != 2 {
		t.Fatalf("failed = %v, %v, %v, ran = %q", firstFailed, otherFailed, repeatFailed, commands.all())
	}
}

func TestStartSessionStartsTheProviderTheInputNames(t *testing.T) {
	fixture, checkout := startFixture(t)
	commands := recordWindowCommands(t)
	fixture.second = &fakeProvider{program: "second-agent"}
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	_, failed := client.Call(t, "start_session", map[string]any{"pull_request": fixture.signIn.URL, "provider": "second", "prompt": "Fix it."})

	ran := commands.all()
	if failed || len(ran) != 1 || !slices.Equal(ran[0][:3], []string{"open-window", "--cwd=" + checkout, "second-agent"}) {
		t.Fatalf("failed = %v, ran = %q", failed, ran)
	}
}

func TestStartSessionRefusesAProviderThatIsNotConfiguredAndNamesTheOnesThatCanStart(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	fixture.second = &fakeProvider{program: "second-agent"}
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	text, failed := client.Call(t, "start_session", map[string]any{"repository": fixture.source.Name, "provider": "missing", "prompt": "Fix it."})

	if !failed || !strings.Contains(text, "fake, second") || len(commands.all()) != 0 {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
}

func TestStartSessionRefusesARepositoryWhosePlaceInTheCloneRootIsAnothersListedDirectory(t *testing.T) {
	fixture, checkout := startFixture(t)
	commands := recordWindowCommands(t)
	plugintest.Clone(t, checkout)
	plugintest.ReplaceRemotes(t, map[string]map[string]string{checkout: {"origin": "git@example.test:zeta/" + fixture.source.Name}})
	fixture.topLevel = fmt.Sprintf("repositories = [%q]\n", checkout)
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	forPullRequest, pullRequestFailed := startSession(t, client, fixture.signIn.URL)
	forRepository, repositoryFailed := startRepositorySession(t, client, fixture.source.Name, "Look into the flaky tests.")

	refusal := fixture.source.FullName() + " has no clone; list its directory in repositories; no session was started"
	if !pullRequestFailed || !repositoryFailed || forPullRequest != refusal || forRepository != refusal || len(commands.all()) != 0 {
		t.Fatalf("results = %q and %q, ran = %q", forPullRequest, forRepository, commands.all())
	}
}

func TestStartSessionForAShortNameOfTwoCheckoutsNamesBothAndTakesTheOwnerAndName(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	other := plugintest.Clone(t, filepath.Join(t.TempDir(), "fork"))
	otherName := "zeta/" + fixture.source.Name
	plugintest.ReplaceRemotes(t, map[string]map[string]string{other: {"origin": "git@example.test:" + otherName}})
	fixture.topLevel = fmt.Sprintf("repositories = [%q]\n", other)
	fixture.requests = []requests.Request{{ID: otherName + "#3", URL: "https://example.test/issues/3", Key: "issue-3", Repository: otherName, Title: "Retry failed payments"}}
	client := fixture.servedAfterLoad(t, &fakeProvider{})
	eventually(t, "the requests board to load", func() bool {
		text, _ := client.Call(t, "list_requests", nil)
		return strings.Contains(text, fixture.requests[0].URL)
	})

	refusal, refused := startRepositorySession(t, client, fixture.source.Name, "Look into the flaky tests.")
	_, failed := startRepositorySession(t, client, otherName, "Look into the slow tests.")

	ran := commands.all()
	if !refused || !strings.Contains(refusal, fixture.source.FullName()+", "+otherName) || failed || len(ran) != 1 || ran[0][1] != "--cwd="+other {
		t.Fatalf("refusal = %q, failed = %v, ran = %q", refusal, failed, ran)
	}
}

func TestStartSessionForAShortNameSharedWithARepositoryThatOnlyHasPlansNamesBoth(t *testing.T) {
	listed := pullrequests.Repository{Owner: "acme", Name: "storefront"}
	planned := agentplans.Row{Repository: "zeta/storefront", Checkout: "/zeta/storefront"}
	rows := map[string][]plugin.ToolRow{
		pullrequests.BoardName: {{Row: pullrequests.Row{PullRequest: pullrequests.PullRequest{Repository: listed}, Checkout: "/acme/storefront"}}},
		agentplans.BoardName:   {{Row: planned}},
	}
	call := plugin.ToolCall{Rows: func(boardName string) []plugin.ToolRow { return rows[boardName] }}

	checkout, err := checkoutOfRepository(call, listed.Name)

	if err == nil || !strings.Contains(err.Error(), listed.FullName()+", "+planned.Repository) {
		t.Fatalf("checkout = %q, error = %v, want an error that names both repositories", checkout, err)
	}
}

func TestSessionNamesUseTheRepositoryNameWhenItIsWrittenWithItsOwner(t *testing.T) {
	const repository = "acme/storefront"
	row := agentplans.Row{Repository: repository, Doc: agentplans.Doc{File: "plan/sign-in.md"}}
	call := plugin.ToolCall{Rows: func(boardName string) []plugin.ToolRow {
		if boardName != agentplans.BoardName {
			return nil
		}
		return []plugin.ToolRow{{Row: row}}
	}}
	cases := map[string]func() (string, error){
		"a session for a document": func() (string, error) {
			target, err := documentTarget(call, repository, row.Doc.File)
			return target.sessionName, err
		},
		"a session for a repository": func() (string, error) {
			row := row
			row.Checkout = "/checkout"
			starter := &sessionStarter{now: time.Now}
			target, err := starter.repositoryTarget(plugin.ToolCall{Rows: func(boardName string) []plugin.ToolRow {
				if boardName != agentplans.BoardName {
					return nil
				}
				return []plugin.ToolRow{{Row: row}}
			}}, repository, "Look into it.")
			return target.sessionName, err
		},
		"a session taking over a plan": func() (string, error) {
			return documentHandoff(row, Session{}).sessionName, nil
		},
	}

	for name, sessionName := range cases {
		t.Run(name, func(t *testing.T) {
			named, err := sessionName()

			if err != nil || !strings.HasPrefix(named, "storefront-") {
				t.Fatalf("name = %q, error = %v", named, err)
			}
		})
	}
}

func TestAStartedSessionIsRecordedWithItsPromptAndWhatItIsFor(t *testing.T) {
	fixture, _ := startFixture(t)
	recordWindowCommands(t)
	listener := &eventListener{}
	client := fixture.serve(t, &fakeProvider{}, listener.plugin())
	eventually(t, "the board to load", func() bool {
		text, _ := client.Call(t, "list_pull_requests", nil)
		return strings.Contains(text, fixture.signIn.URL)
	})

	startSession(t, client, fixture.signIn.URL)

	eventually(t, "the event", func() bool { return len(listener.received()) == 1 })
	name := fixture.source.Name + "-1"
	event := listener.received()[0]
	if event.Kind != EventSessionStarted || event.RowKey != "" || event.Actor != actorAgent ||
		event.Summary != "started "+name+" for "+fixture.signIn.URL || event.Detail != "CI failed on the lint step. Fix it." {
		t.Fatalf("event = %+v", event)
	}
}
