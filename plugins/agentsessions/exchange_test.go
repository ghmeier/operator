package agentsessions

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ghmeier/operator/internal/plugin"
)

type fakeExchange struct {
	missing bool
	joined  []Session
	sent    map[string]string
	answers []Answer
	listErr error
	checks  []plugin.Check
	program plugin.SetupProgram

	questions map[string][]Question
	replies   []string
	fails     func()
}

func (exchange *fakeExchange) Available() bool        { return !exchange.missing }
func (exchange *fakeExchange) Checks() []plugin.Check { return exchange.checks }
func (exchange *fakeExchange) SetupPrograms() []plugin.SetupProgram {
	return []plugin.SetupProgram{exchange.program}
}
func (exchange *fakeExchange) Sessions() ([]Session, error) {
	if exchange.listErr != nil {
		return nil, exchange.listErr
	}
	return exchange.joined, nil
}
func (exchange *fakeExchange) Answers() ([]Answer, error) { return exchange.answers, nil }
func (exchange *fakeExchange) AnswerCommand() string      { return "exchange answer" }
func (exchange *fakeExchange) Send(sessionID, message string) error {
	exchange.sent[sessionID] = message
	return nil
}

func (exchange *fakeExchange) Questions(sessionID string) ([]Question, error) {
	return exchange.questions[sessionID], nil
}
func (exchange *fakeExchange) Answer(question Question, text string) error {
	if fails := exchange.fails; fails != nil {
		exchange.fails = nil
		fails()
		return errors.New("that question is no longer open")
	}
	exchange.replies = append(exchange.replies, question.Address+": "+text)
	return nil
}

func useExchange(t *testing.T, exchange *fakeExchange) {
	t.Helper()
	exchange.sent = map[string]string{}
	original := registeredExchange
	t.Cleanup(func() { registeredExchange = original })
	RegisterExchange(exchange)
}

func TestTheSessionsBoardShowsTheWorkingSessionsAndTheExchangesFailure(t *testing.T) {
	exchange := &fakeExchange{listErr: errors.New("the exchange is broken")}
	useExchange(t, exchange)
	fixture := newBoardFixture()
	fixture.noPullRequests = true
	session := fixture.workingOn("storefront-1", fixture.signIn)

	model := fixture.start(t, &fakeProvider{sessions: []Session{session}})

	if lineWith(model, session.Name) == "" || lineWith(model, exchange.listErr.Error()) == "" {
		t.Fatalf("screen:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestAnEndedLocalSessionThatJoinedTheExchangeIsNotMatchedWhileTheExchangeFails(t *testing.T) {
	joined := onBranch("payments", "storefront", "main")
	local := &fakeProvider{sessions: []Session{joined}}
	exchange := &fakeExchange{joined: []Session{joined}}
	combined := combinedProvider{members: []namedProvider{newNamedProvider("fake", local)}, memory: &sessionMemory{}, exchange: exchange}
	if _, err := combined.matchableSessions(); err != nil {
		t.Fatal(err)
	}
	local.sessions = nil
	exchange.listErr = errors.New("the exchange is broken")

	sessions, err := combined.matchableSessions()

	if err != nil || len(sessions) != 0 {
		t.Fatalf("sessions = %+v, error = %v, expected none", sessions, err)
	}
}

func TestASessionOfAFailingProviderThatTheExchangeStillListsIsMatchedOnce(t *testing.T) {
	joined := onBranch("payments", "storefront", "main")
	failing := &fakeProvider{sessions: []Session{joined}}
	combined := combinedProvider{
		members:  []namedProvider{newNamedProvider("failing", failing), newNamedProvider("working", &fakeProvider{})},
		memory:   &sessionMemory{},
		exchange: &fakeExchange{joined: []Session{joined}},
	}
	if _, err := combined.matchableSessions(); err != nil {
		t.Fatal(err)
	}
	failing.listErr = errors.New("the provider is broken")

	sessions, err := combined.matchableSessions()

	if err != nil || len(sessions) != 1 || sessions[0].Provider != "failing" {
		t.Fatalf("sessions = %+v, error = %v, expected the one session once", sessions, err)
	}
}

func TestSetupKnowsTheChecksAndTheProgramOfAnExchange(t *testing.T) {
	finding := plugin.Finding{Severity: plugin.Suggestion, Text: "the exchange program is missing"}
	program := plugin.SetupProgram{Name: "missing-exchange-program", Install: "install the exchange program"}
	useExchange(t, &fakeExchange{missing: true, program: program, checks: []plugin.Check{{Title: "exchange", Run: func() []plugin.Finding { return []plugin.Finding{finding} }}}})
	registerFake(t, &fakeProvider{})
	path := filepath.Join(t.TempDir(), "config.toml")
	text := fmt.Sprintf("plugins = [%q]\n[agent_sessions]\nprovider = \"fake\"\n", pluginName)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var report strings.Builder

	plugin.WriteSetup(plugin.SetupStreams{Output: &report}, path, []plugin.Plugin{&agentSessionsPlugin{now: time.Now}})

	if !strings.Contains(report.String(), finding.Text) || !strings.Contains(report.String(), program.Install) {
		t.Fatalf("report:\n%s", report.String())
	}
}

func TestAMessageTakesTheExchangeOnlyToASessionThatJoinedIt(t *testing.T) {
	const message = "Please rebase."
	tests := []struct {
		name         string
		exchange     *fakeExchange
		overExchange string
		overProvider func(exchange Exchange, sessionName string) string
	}{
		{"joined", &fakeExchange{joined: []Session{{ID: "id-storefront-1"}}}, message, nil},
		{"not joined", &fakeExchange{}, "", func(exchange Exchange, name string) string {
			return message + "\n\n" + exchangeAnswerLine(exchange, name)
		}},
		{"not installed", &fakeExchange{missing: true}, "", func(_ Exchange, name string) string { return message + "\n\n" + answerLine(name) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useExchange(t, test.exchange)
			fixture := newBoardFixture()
			session := fixture.workingOn("storefront-1", fixture.signIn)
			provider := &fakeProvider{sessions: []Session{session}}
			client := fixture.serve(t, provider)

			text, failed := client.Call(t, "message_session", map[string]any{"session_id": session.ID, "message": message})

			if failed || test.exchange.sent[session.ID] != test.overExchange {
				t.Fatalf("answer = %q, over the exchange = %q", text, test.exchange.sent[session.ID])
			}
			if test.overProvider == nil {
				if len(provider.sent) != 0 {
					t.Fatalf("the provider also sent %+v", provider.sent)
				}
				return
			}
			if expected := test.overProvider(test.exchange, session.Name); len(provider.sent) != 1 || provider.sent[0].text != expected {
				t.Fatalf("the provider sent %+v, expected %q", provider.sent, expected)
			}
		})
	}
}

func TestASessionThatOnlyTheExchangeKnowsShowsOnItsPullRequestAndGetsMessages(t *testing.T) {
	const message = "Please rebase."
	fixture := newBoardFixture()
	elsewhere := onBranch("claude, desktop", fixture.source.Owner+"/"+fixture.source.Name, fixture.signIn.HeadBranch)
	here := onBranch("storefront-1", fixture.source.Name, fixture.tidy.HeadBranch)
	exchange := &fakeExchange{joined: []Session{elsewhere, here}}
	useExchange(t, exchange)
	client := fixture.serve(t, &fakeProvider{sessions: []Session{here}})

	listed, _ := client.Call(t, "list_sessions", map[string]any{})
	text, failed := client.Call(t, "message_session", map[string]any{"session_id": elsewhere.ID, "message": message})

	if strings.Count(listed, here.ID) != 1 || strings.Count(listed, elsewhere.ID) != 1 {
		t.Fatalf("listed = %s", listed)
	}
	if failed || exchange.sent[elsewhere.ID] != message {
		t.Fatalf("answer = %q, sent = %v", text, exchange.sent)
	}
}

func TestAnAnswerBecomesAReplyEventThatNamesTheSessionOnce(t *testing.T) {
	session := Session{ID: "one", Name: "storefront-1"}
	provider := &fakeProvider{sessions: []Session{session}}
	at := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		answer  Answer
		summary string
		detail  string
		rowKey  string
	}{
		{"from a listed session", Answer{ID: "m1", SessionID: session.ID, Text: "Rebased it.\nCI is green.", At: at}, "storefront-1: Rebased it.", "Rebased it.\nCI is green.", "/one"},
		{"that already names it", Answer{ID: "m2", SessionID: session.ID, Text: "storefront-1: Rebased it.", At: at}, "storefront-1: Rebased it.", "storefront-1: Rebased it.", "/one"},
		{"from a session no provider lists", Answer{ID: "m3", SessionID: "other", From: "codex in billing", Text: "Rebased it.", At: at}, "codex in billing: Rebased it.", "Rebased it.", ""},
		{"from outside a session", Answer{ID: "m4", Text: "billing-2: Rebased it.", At: at}, "billing-2: Rebased it.", "billing-2: Rebased it.", ""},
		{"from a mailbox", Answer{ID: "m5", Mailbox: "@cloud@vm", From: "@cloud on vm", Text: "Rebased it.", At: at}, "@cloud on vm: Rebased it.",
			"Rebased it.\n\nTo answer, call message_session with session_id \"@cloud@vm\".", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			events, err := answerFeed(&fakeExchange{answers: []Answer{test.answer}}, provider).Poll()

			if err != nil || len(events) != 1 {
				t.Fatalf("events = %+v, %v", events, err)
			}
			event := events[0]
			if event.Kind != EventSessionReply || event.RowKey != test.rowKey || event.Summary != test.summary || event.ID != test.answer.ID || event.Detail != test.detail || !event.Time.Equal(at) {
				t.Fatalf("event = %+v", event)
			}
		})
	}
}

func TestAPollWithNoNewAnswerListsNoSessionsAndStillReturnsTheEvents(t *testing.T) {
	session := Session{ID: "one", Name: "storefront-1"}
	provider := &fakeProvider{sessions: []Session{session}}
	feed := answerFeed(&fakeExchange{answers: []Answer{{ID: "m1", SessionID: session.ID, Text: "Rebased it."}}}, provider)
	first, err := feed.Poll()
	if err != nil {
		t.Fatal(err)
	}
	provider.listErr = errors.New("sessions were listed again")

	second, err := feed.Poll()

	if err != nil || !reflect.DeepEqual(second, first) || !strings.HasPrefix(second[0].Summary, session.Name) {
		t.Fatalf("first = %+v, second = %+v, %v", first, second, err)
	}
}

func TestTheReplyToolIsOfferedOnlyWithoutTheExchange(t *testing.T) {
	for name, installed := range map[string]bool{"installed": true, "not installed": false} {
		t.Run(name, func(t *testing.T) {
			useExchange(t, &fakeExchange{missing: !installed})

			listed := newBoardFixture().serve(t, &fakeProvider{}).Tools(t)

			if offered := slices.ContainsFunc(listed, func(tool *mcp.Tool) bool { return tool.Name == "reply" }); offered == installed {
				t.Fatalf("offered = %t", offered)
			}
		})
	}
}

func TestMessageSessionAnswersAMailboxOverTheExchange(t *testing.T) {
	const mailbox, message = "@cloud@vm", "It is merged."
	exchange := &fakeExchange{}
	useExchange(t, exchange)
	provider := &fakeProvider{}
	client := newBoardFixture().serve(t, provider)

	text, failed := client.Call(t, "message_session", map[string]any{"session_id": mailbox, "message": message})

	if failed || exchange.sent[mailbox] != message || len(provider.sent) != 0 {
		t.Fatalf("answer = %q, over the exchange = %v, over the provider = %+v", text, exchange.sent, provider.sent)
	}
}
