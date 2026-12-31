package agentsessions

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

type eventListener struct {
	mutex  sync.Mutex
	events []plugin.Event
}

func (listener *eventListener) plugin() plugin.Plugin {
	return fakeListenerPlugin{listener: listener}
}

func (listener *eventListener) received() []plugin.Event {
	listener.mutex.Lock()
	defer listener.mutex.Unlock()
	return append([]plugin.Event(nil), listener.events...)
}

type fakeListenerPlugin struct{ listener *eventListener }

func (fakeListenerPlugin) Name() string { return "listener" }

func (fakeListenerPlugin) Flags(*flag.FlagSet) {}

func (fake fakeListenerPlugin) Setup(host *plugin.Host) error {
	host.Subscribe(func(events []plugin.Event) tea.Cmd {
		fake.listener.mutex.Lock()
		defer fake.listener.mutex.Unlock()
		fake.listener.events = append(fake.listener.events, events...)
		return nil
	})
	return nil
}

func eventually(t *testing.T, description string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", description)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestReplyPublishesASessionReplyEventWithTheFullTextInDetailAndRefusesABlankMessage(t *testing.T) {
	fixture := newBoardFixture()
	listener := &eventListener{}
	client := fixture.serve(t, &fakeProvider{}, listener.plugin())
	message := "Renamed the helper.\nThe tests pass."

	_, failed := client.Call(t, "reply", map[string]any{"session": "storefront-1", "message": message, "pull_request": fixture.signIn.URL})

	if failed {
		t.Fatal("the call failed")
	}
	eventually(t, "the event", func() bool { return len(listener.received()) == 1 })
	event := listener.received()[0]
	if event.Kind != EventSessionReply || event.Summary != "storefront-1: Renamed the helper." {
		t.Fatalf("event = %+v", event)
	}
	if !strings.Contains(event.Detail, message) || !strings.Contains(event.Detail, fixture.signIn.URL) {
		t.Fatalf("detail = %q", event.Detail)
	}

	_, failed = client.Call(t, "reply", map[string]any{"session": "storefront-1", "message": "  "})
	client.Call(t, "list_sessions", nil)

	if !failed || len(listener.received()) != 1 {
		t.Fatalf("failed = %v, events = %+v", failed, listener.received())
	}
}

func TestListSessionsReportsEachSessionAndTheNewestComesFirst(t *testing.T) {
	fixture := newBoardFixture()
	older := fixture.workingOn("storefront-1", fixture.signIn)
	newer := fixture.workingOn("storefront-2", fixture.tidy)
	newer.LastActive = older.LastActive.Add(time.Hour)
	newer.Status = StatusBusy
	newer.WorksOn = nil
	newer.URL = "https://agents.test/newer"
	newer.LastReply = Reply{Text: "Rebased it.", At: newer.LastActive}
	newer.Documents = []DocumentReference{{File: "plan/2026-11-25-sign-in.md"}, {Repository: "acme/billing", File: "plan/invoices.md"}}
	client := fixture.serve(t, &fakeProvider{sessions: []Session{older, newer}})

	text, failed := client.Call(t, "list_sessions", nil)

	var listed []sessionSummary
	if err := json.Unmarshal([]byte(text), &listed); failed || err != nil || len(listed) != 2 {
		t.Fatalf("text = %q, failed = %v, err = %v", text, failed, err)
	}
	if listed[0].ID != newer.ID || listed[0].Provider != "fake" || listed[0].Status != StatusBusy || listed[1].ID != older.ID {
		t.Fatalf("listed = %+v", listed)
	}
	mention := fmt.Sprintf("%s/%s#%d", fixture.source.Owner, fixture.source.Name, fixture.tidy.Number)
	if len(listed[0].PullRequests) != 1 || listed[0].PullRequests[0] != mention {
		t.Fatalf("pull requests = %v, expected %q", listed[0].PullRequests, mention)
	}
	workedOn := fmt.Sprintf("%s#%d", fixture.source.FullName(), fixture.signIn.Number)
	if listed[0].WorksOn == nil || len(listed[0].WorksOn) != 0 || !slices.Equal(listed[1].WorksOn, []string{workedOn}) {
		t.Fatalf("works on = %v and %v, expected none and %q", listed[0].WorksOn, listed[1].WorksOn, workedOn)
	}
	if !slices.Equal(listed[0].Documents, []string{newer.Documents[0].String(), newer.Documents[1].String()}) || len(listed[1].Documents) != 0 {
		t.Fatalf("documents = %v and %v, expected %v and none", listed[0].Documents, listed[1].Documents, newer.Documents)
	}
	if listed[0].URL != newer.URL || listed[0].LastReply != newer.LastReply.Text || listed[1].URL != "" || listed[1].LastReply != "" {
		t.Fatalf("pages and replies = %+v and %+v", listed[0], listed[1])
	}
}

func TestMessageSessionSendsToTheSessionWithTheIdAndEndsWithTheReplyLine(t *testing.T) {
	fixture := newBoardFixture()
	session := fixture.workingOn("storefront-1", fixture.signIn)
	other := fixture.workingOn("storefront-2", fixture.tidy)
	provider := &fakeProvider{sessions: []Session{session, other}}
	client := fixture.serve(t, provider)

	_, failed := client.Call(t, "message_session", map[string]any{"session_id": session.ID, "message": "Please rebase."})

	if failed || len(provider.sent) != 1 || provider.sent[0].session.ID != session.ID {
		t.Fatalf("failed = %v, sent = %+v", failed, provider.sent)
	}
	if expected := "Please rebase.\n\n" + answerLine(session.Name); provider.sent[0].text != expected {
		t.Fatalf("text = %q, expected %q", provider.sent[0].text, expected)
	}
}

func TestMessageSessionNamesAnIdNoSessionHasAndSendsNothing(t *testing.T) {
	fixture := newBoardFixture()
	provider := &fakeProvider{sessions: []Session{fixture.workingOn("storefront-1", fixture.signIn)}}
	client := fixture.serve(t, provider)

	text, failed := client.Call(t, "message_session", map[string]any{"session_id": "id-missing", "message": "Hello."})

	if !failed || !strings.Contains(text, "id-missing") || len(provider.sent) != 0 {
		t.Fatalf("text = %q, failed = %v, sent = %+v", text, failed, provider.sent)
	}
}

func TestMessageActionEndsWithTheReplyLineOnlyWhenTheSessionCanReachTheToolServer(t *testing.T) {
	for name, server := range map[string]struct {
		address   string
		remote    bool
		reachable bool
	}{
		"configured":                  {address: "127.0.0.1:7341", reachable: true},
		"not configured":              {},
		"configured, remote sessions": {address: "127.0.0.1:7341", remote: true},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newBoardFixture()
			fixture.toolAddress = server.address
			session := fixture.workingOn("storefront-1", fixture.signIn)
			provider := &fakeProvider{sessions: []Session{session}, remote: server.remote}
			model := fixture.start(t, provider)
			editorWrites(t, prefillFor(fixture)+"\n\nPlease rename the helper.")

			plugintest.Press(t, model, "c")

			if len(provider.sent) != 1 {
				t.Fatalf("sent = %+v", provider.sent)
			}
			text := provider.sent[0].text
			if server.reachable && !strings.HasSuffix(text, "Please rename the helper.\n\n"+answerLine(session.Name)) {
				t.Fatalf("text = %q, expected it to end with the reply line", text)
			}
			if !server.reachable && strings.Contains(text, answerLine(session.Name)) {
				t.Fatalf("text = %q, expected no reply line", text)
			}
		})
	}
}

func TestMessageSessionSaysQueuedForWhenTheProviderOnlyQueuesTheMessage(t *testing.T) {
	fixture := newBoardFixture()
	session := fixture.workingOn("storefront-1", fixture.signIn)
	client := fixture.serve(t, &fakeProvider{sessions: []Session{session}, queued: true})

	text, failed := client.Call(t, "message_session", map[string]any{"session_id": session.ID, "message": "Please rebase."})

	if failed || !strings.Contains(text, `"queued_for":"`+session.Name+`"`) || strings.Contains(text, "sent_to") {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
}

func TestMessageSessionRecordsAMessageOnceWhenItIsDeliveredAndNotWhenSendingFails(t *testing.T) {
	fixture := newBoardFixture()
	session := fixture.workingOn("storefront-1", fixture.signIn)
	provider := &fakeProvider{sessions: []Session{session}, sendErr: errors.New("the session is gone")}
	listener := &eventListener{}
	client := fixture.serve(t, provider, listener.plugin())
	client.Call(t, "message_session", map[string]any{"session_id": session.ID, "message": "This one is lost."})
	provider.sendErr = nil
	message := "Please rebase.\nThen push."

	client.Call(t, "message_session", map[string]any{"session_id": session.ID, "message": message})

	eventually(t, "the event", func() bool { return len(listener.received()) > 0 })
	events := listener.received()
	event := events[0]
	if len(events) != 1 || event.Kind != EventSessionMessage || event.Board != pluginName || event.RowKey != "fake/"+session.ID ||
		event.Summary != "to "+session.Name+": Please rebase." || event.Detail != message || event.Actor != actorAgent {
		t.Fatalf("events = %+v", events)
	}
}

func TestAMessageSentFromABoardIsRecordedAsThePersons(t *testing.T) {
	fixture := newBoardFixture()
	fixture.noPullRequests = true
	session := fixture.workingOn("storefront-1", fixture.signIn)
	listener := &eventListener{}
	observed := plugintest.Observe(fixture.host(t, &fakeProvider{sessions: []Session{session}}, listener.plugin()).Model())
	program := plugintest.RunProgram(t, observed)
	program.Send(tea.WindowSizeMsg{Width: 200, Height: 30})
	observed.WaitForScreen(t, session.Name)
	message := "Please rename the helper."
	editorWrites(t, message)

	program.Send(plugintest.KeyMessage("c"))

	eventually(t, "the event", func() bool { return len(listener.received()) == 1 })
	if event := listener.received()[0]; event.Kind != EventSessionMessage || event.Detail != message || event.Actor != ActorPerson {
		t.Fatalf("event = %+v", event)
	}
}
