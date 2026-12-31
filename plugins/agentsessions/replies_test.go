package agentsessions

import (
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
)

func TestAReplyIsPublishedOnceWhenItCameAfterOprStarted(t *testing.T) {
	started := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	session := Session{ID: "41", Name: "Sign-in form", URL: "https://agents.test/41", LastReply: Reply{Text: "Old answer", At: started.Add(-time.Hour)}}
	provider := &fakeProvider{sessions: []Session{session}}
	var published []plugin.Event
	combined := combinedProvider{
		members: []namedProvider{newNamedProvider("fake", provider)},
		replies: newReplyWatcher(func(events ...plugin.Event) { published = append(published, events...) }, started),
	}
	combined.Sessions()
	provider.sessions[0].LastReply = Reply{Text: "Rebased it.\nCI is green.", At: started.Add(time.Minute)}

	combined.Sessions()
	combined.Sessions()

	if len(published) != 1 || published[0].Kind != EventSessionReply || published[0].RowKey != "fake/"+session.ID || published[0].Summary != "Sign-in form: Rebased it." {
		t.Fatalf("published = %+v", published)
	}
	if detail := published[0].Detail; !strings.Contains(detail, "CI is green.") || !strings.Contains(detail, session.URL) {
		t.Fatalf("detail = %q", detail)
	}
}

func TestAReplyIsPublishedOnlyForSessionsWhoseProviderDoesNotAnswerThroughTheToolServer(t *testing.T) {
	fixture := newBoardFixture()
	fixture.now = func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC) }
	repliedAt := fixture.now().Add(time.Minute)
	listener := &eventListener{}
	reaching := fixture.workingOn("reaching", fixture.signIn)
	reaching.LastReply = Reply{Text: "From the transcript.", At: repliedAt}
	external := fixture.workingOn("external", fixture.tidy)
	external.LastReply = Reply{Text: "From the external program.", At: repliedAt}
	fixture.second = &fakeProvider{sessions: []Session{external}, remote: true}
	client := fixture.serve(t, &fakeProvider{sessions: []Session{reaching}}, listener.plugin())

	client.Call(t, "list_sessions", nil)

	eventually(t, "the external reply", func() bool { return len(listener.received()) == 1 })
	client.Call(t, "list_sessions", nil)
	if events := listener.received(); len(events) != 1 || events[0].Summary != "external: From the external program." {
		t.Fatalf("events = %+v", events)
	}
}
