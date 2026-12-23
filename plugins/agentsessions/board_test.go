package agentsessions

import (
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func TestTheSessionsBoardListsAndMessagesASessionLinkedToNothing(t *testing.T) {
	const message = "What are you working on?"
	fixture := newBoardFixture()
	unlinked := onBranch("billing-1", "acme/billing", "main")
	provider := &fakeProvider{sessions: []Session{unlinked}}
	model := fixture.start(t, provider)
	editorWrites(t, message)

	plugintest.Press(t, model, "tab")
	line := lineWith(model, unlinked.Name)
	plugintest.Press(t, model, "c")

	if !strings.Contains(line, unlinked.Repository) || !strings.Contains(line, unlinked.Branch) {
		t.Fatalf("line = %q", line)
	}
	if len(provider.sent) != 1 || provider.sent[0].session.ID != unlinked.ID || provider.sent[0].text != message {
		t.Fatalf("sent = %+v", provider.sent)
	}
}

func TestViewingASessionShowsWhatItMentionedAndItsLastReply(t *testing.T) {
	fixture := newBoardFixture()
	session := fixture.mentioning("storefront-1", fixture.signIn)
	session.Documents = []DocumentReference{{File: "plan/dates.md"}}
	session.LastReply = Reply{Text: "Rebased it."}
	model := fixture.start(t, &fakeProvider{sessions: []Session{session}})

	plugintest.Press(t, model, "tab", "enter")

	screen := strings.Join(screenLines(model), "\n")
	for _, expected := range append(mentionsOf(session), session.LastReply.Text) {
		if !strings.Contains(screen, expected) {
			t.Fatalf("screen lacks %q:\n%s", expected, screen)
		}
	}
}
