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
		members: []namedProvider{{name: "fake", provider: provider}},
		replies: newReplyWatcher(func(events ...plugin.Event) { published = append(published, events...) }, started),
	}
	combined.Sessions()
	provider.sessions[0].LastReply = Reply{Text: "Rebased it.\nCI is green.", At: started.Add(time.Minute)}

	combined.Sessions()
	combined.Sessions()

	if len(published) != 1 || published[0].Kind != EventSessionReply || published[0].Summary != "Sign-in form: Rebased it." {
		t.Fatalf("published = %+v", published)
	}
	if detail := published[0].Detail; !strings.Contains(detail, "CI is green.") || !strings.Contains(detail, session.URL) {
		t.Fatalf("detail = %q", detail)
	}
}
