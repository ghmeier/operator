package agentsessions

import (
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

type replyWatcher struct {
	publish func(events ...plugin.Event)
	since   time.Time

	mutex sync.Mutex
	seen  map[string]time.Time
}

func newReplyWatcher(publish func(events ...plugin.Event), since time.Time) *replyWatcher {
	return &replyWatcher{publish: publish, since: since, seen: map[string]time.Time{}}
}

func answersThroughTool(toolServer bool, provider Provider) bool {
	return toolServer && reachesToolServer(provider)
}

func (watcher *replyWatcher) publishNewReplies(sessions []Session) {
	watcher.publish(watcher.newReplies(sessions)...)
}

func (watcher *replyWatcher) newReplies(sessions []Session) []plugin.Event {
	watcher.mutex.Lock()
	defer watcher.mutex.Unlock()
	var events []plugin.Event
	for _, session := range sessions {
		key := session.Provider + "/" + session.ID
		latest, known := watcher.seen[key]
		if !known {
			latest = watcher.since
		}
		if reply := session.LastReply; reply.At.After(latest) {
			watcher.seen[key] = reply.At
			events = append(events, replyEvent(session))
		}
	}
	return events
}

func replyEvent(session Session) plugin.Event {
	reply := session.LastReply
	detail := reply.Text
	if session.URL != "" {
		detail += "\n\nSession: " + session.URL
	}
	return plugin.Event{
		Board: pluginName, Kind: EventSessionReply, Summary: session.Name + ": " + ui.FirstLineOfText(reply.Text), Detail: detail, Time: reply.At,
		ID: session.Provider + "/" + session.ID + "@" + reply.At.UTC().Format(time.RFC3339Nano),
	}
}
