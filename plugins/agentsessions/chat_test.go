package agentsessions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func (provider *fakeProvider) Watch(ctx context.Context, _ Session, update func(ChatUpdate)) error {
	for _, said := range provider.conversation {
		update(said)
	}
	if provider.watchErr == nil {
		provider.watchContext = ctx
	}
	return provider.watchErr
}

func said(fromPerson bool, text string) ChatUpdate {
	return ChatUpdate{Message: &ChatMessage{FromPerson: fromPerson, Text: text, At: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}}
}

func openChat(t *testing.T, provider *fakeProvider) *plugin.Model {
	t.Helper()
	fixture := newBoardFixture()
	fixture.chat = true
	provider.sessions = []Session{fixture.mentioning("storefront-1", fixture.signIn)}
	model := fixture.start(t, provider)
	plugintest.Press(t, model, "c")
	return model
}

func typeText(t *testing.T, model *plugin.Model, text string) {
	t.Helper()
	for _, letter := range text {
		plugintest.Press(t, model, string(letter))
	}
}

func TestChatShowsTheConversationAndWhatTheAgentIsDoing(t *testing.T) {
	model := openChat(t, &fakeProvider{conversation: []ChatUpdate{
		said(true, "Please rebase."), said(false, "Rebased **it**."), {Message: &ChatMessage{Sender: "Parent agent", Text: "Now merge."}}, {Status: StatusBusy, Detail: "Waiting for CI"},
	}, watchErr: context.Canceled})

	screen := strings.Join(screenLines(model), "\n")

	you, agent := strings.Index(screen, "Please rebase."), strings.Index(screen, "Rebased it.")
	parent := strings.Index(screen, "Parent agent")
	if you < 0 || agent < you || parent < agent {
		t.Fatalf("screen = %s", screen)
	}
}

func TestChatHeaderTellsWhatTheSessionIsDoing(t *testing.T) {
	for name, test := range map[string]struct {
		message  chatUpdatesMessage
		expected string
	}{
		"busy":         {chatUpdatesMessage{updates: []ChatUpdate{{Status: StatusBusy, Detail: "Waiting for CI\nstill"}}}, "working: Waiting for CI"},
		"blocked":      {chatUpdatesMessage{updates: []ChatUpdate{{Status: StatusBlocked}}}, "waiting for you"},
		"disconnected": {chatUpdatesMessage{ended: true, err: errors.New("sign in first")}, "Not live: sign in first"},
	} {
		t.Run(name, func(t *testing.T) {
			screen := newChatScreen(&fakeProvider{}, nil, Session{Name: "storefront-1"}, plugin.Selection{}, topic{})
			test.message.feed = screen.feed

			screen.Update(test.message)

			if header, _, _ := strings.Cut(screen.View(120, 20), "\n"); !strings.Contains(header, test.expected) {
				t.Fatalf("header = %q", header)
			}
		})
	}
}

func TestChatSendsWhatIsTypedIncludingDigits(t *testing.T) {
	provider := &fakeProvider{}
	model := openChat(t, provider)

	typeText(t, model, "fix 2 tests")
	plugintest.Press(t, model, "enter")

	if len(provider.sent) != 1 || !strings.HasSuffix(provider.sent[0].text, "fix 2 tests") {
		t.Fatalf("sent = %+v", provider.sent)
	}
	if lineWith(model, "You · sent") == "" || lineWith(model, " fix 2 tests") == "" {
		t.Fatalf("screen = %q", screenLines(model))
	}
}

func TestChatNamesThePullRequestUntilAMessageIsDelivered(t *testing.T) {
	provider := &fakeProvider{sendErr: errors.New("try again")}
	model := openChat(t, provider)
	typeText(t, model, "rebase")
	plugintest.Press(t, model, "enter")
	provider.sendErr, provider.sent = nil, nil

	plugintest.Press(t, model, "enter")
	typeText(t, model, "thanks")
	plugintest.Press(t, model, "enter")

	first := fmt.Sprintf("[PR #%d] rebase", newBoardFixture().signIn.Number)
	if len(provider.sent) != 2 || provider.sent[0].text != first || provider.sent[1].text != "thanks" {
		t.Fatalf("sent = %+v, expected %q and then %q", provider.sent, first, "thanks")
	}
}

func TestChatShowsASentMessageOnceWhenTheConversationHasIt(t *testing.T) {
	screen := newChatScreen(&fakeProvider{}, func(string) error { return nil }, Session{Name: "storefront-1"}, plugin.Selection{}, topic{})
	screen.say("Please rebase.")

	screen.Update(chatUpdatesMessage{feed: screen.feed, updates: []ChatUpdate{said(true, "Please rebase.")}})

	if shown := screen.View(120, 20); strings.Count(shown, "Please rebase.") != 1 || strings.Contains(shown, "sending") {
		t.Fatalf("screen = %s", shown)
	}
}

func TestChatKeepsAReplyBelowASentMessageTheConversationNeverRepeats(t *testing.T) {
	screen := newChatScreen(&fakeProvider{}, func(string) error { return nil }, Session{Name: "storefront-1"}, plugin.Selection{}, topic{})
	screen.Update(screen.say("Please rebase.")())

	screen.Update(chatUpdatesMessage{feed: screen.feed, updates: []ChatUpdate{said(false, "Rebased it.")}})

	shown := ansi.Strip(screen.View(120, 20))
	if sent, reply := strings.Index(shown, "Please rebase."), strings.Index(shown, "Rebased it."); sent < 0 || reply < sent {
		t.Fatalf("screen = %s", shown)
	}
}

func TestChatGivesTheTextBackWhenItWasNotSent(t *testing.T) {
	provider := &fakeProvider{sendErr: errors.New("the session is archived")}
	model := openChat(t, provider)

	typeText(t, model, "hello")
	plugintest.Press(t, model, "enter")

	if lineWith(model, " hello") == "" || lineWith(model, "Not sent: the session is archived") == "" {
		t.Fatalf("screen = %q", screenLines(model))
	}
}

func TestLeavingTheChatStopsFollowingTheConversation(t *testing.T) {
	provider := &fakeProvider{}
	model := openChat(t, provider)

	plugintest.Press(t, model, "esc")

	if provider.watchContext.Err() == nil || lineWith(model, "Add the sign-in form") == "" {
		t.Fatalf("watch stopped = %v, screen = %q", provider.watchContext.Err(), screenLines(model))
	}
}

func TestEscapeKeepsTheChatOpenWhileThereIsUnsentText(t *testing.T) {
	model := openChat(t, &fakeProvider{})
	typeText(t, model, "hello")

	plugintest.Press(t, model, "esc")

	if lineWith(model, "> hello") == "" {
		t.Fatalf("screen = %q", screenLines(model))
	}
}

func TestChatCanWriteTheMessageInTheEditor(t *testing.T) {
	provider := &fakeProvider{}
	model := openChat(t, provider)
	typeText(t, model, "draft")
	editor := editorWrites(t, "First line.\nSecond line.")

	plugintest.Press(t, model, "ctrl+e")

	if len(editor.opened) != 1 || !strings.Contains(editor.opened[0], "About pull request") || !strings.Contains(editor.opened[0], "draft") {
		t.Fatalf("editor opened with %q", editor.opened)
	}
	texts := make([]string, len(provider.sent))
	for index, message := range provider.sent {
		texts[index] = message.text
	}
	if !slices.Equal(texts, []string{"First line.\nSecond line."}) {
		t.Fatalf("sent = %q", texts)
	}
}

func TestSetupRefusesChatWhenNoProviderCanFollowAConversation(t *testing.T) {
	registerTestProvider(t, "messages-only", func(ProviderSettings) (Provider, error) {
		return struct{ Provider }{&fakeProvider{}}, nil
	})
	text := "plugins = [\"agent_sessions\"]\n[agent_sessions]\nprovider = \"messages-only\"\nchat = true\n"

	_, err := plugin.NewHost("config.toml", configtest.Load(t, text), plugin.Registered())

	if err == nil || !strings.Contains(err.Error(), "follow a conversation") {
		t.Fatalf("err = %v", err)
	}
}

func TestAMessageToASessionWhoseProviderCannotFollowAConversationOpensTheEditorInPlaceOfTheChat(t *testing.T) {
	fixture := newBoardFixture()
	fixture.chat = true
	fixture.secondCannotChat = true
	fixture.second = &fakeProvider{sessions: []Session{fixture.mentioning("storefront-2", fixture.signIn)}}
	model := fixture.start(t, &fakeProvider{})
	editor := editorWrites(t, "")

	plugintest.Press(t, model, "c")

	if len(editor.opened) != 1 || lineWith(model, "Message storefront-2") != "" {
		t.Fatalf("editor opened %d times, screen = %q", len(editor.opened), screenLines(model))
	}
}
