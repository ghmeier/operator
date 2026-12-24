package agentsessions

import (
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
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

func TestASessionReportsOnceThatItWaitsForTheUser(t *testing.T) {
	row := func(status Status) plugin.Row {
		return Row{Session: Session{ID: "one", Name: "billing-1", Status: status}}
	}
	tests := []struct {
		name              string
		previous, current plugin.Row
		reported          bool
	}{
		{"starts to wait", row(StatusBusy), row(StatusBlocked), true},
		{"appears already waiting", nil, row(StatusBlocked), true},
		{"still waits", row(StatusBlocked), row(StatusBlocked), false},
		{"continues", row(StatusBlocked), row(StatusBusy), false},
		{"ends", row(StatusBlocked), nil, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			events := sessionsBoard(combinedProvider{}, plugin.Display{}).Changes(test.previous, test.current)

			if reported := len(events) == 1 && events[0].Kind == EventSessionBlocked; reported != test.reported {
				t.Fatalf("events = %+v", events)
			}
		})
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
