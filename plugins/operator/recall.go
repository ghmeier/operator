package operator

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/wholeword"
	"github.com/ghmeier/operator/plugins/agentsessions"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

const (
	conversationTurns = 10
	conversationAge   = 3 * 24 * time.Hour
	earlierTurnCount  = 5

	recalledPullRequestLimit = 10
	pullRequestEventCount    = 15
	sessionEventCount        = 8
)

type recaller struct {
	readRows func(ctx context.Context, boardName string) ([]plugin.ToolRow, bool, error)
	search   plugin.EventSearch
}

type recollection struct {
	sessionsKnown bool
	sessions      []agentsessions.Session

	conversation []pastTurn
	earlierTurns []pastTurn

	pullRequestsKnown   bool
	pullRequests        []recalledPullRequest
	pullRequestsLeftOut int
	sessionHistories    []recalledSession

	historyFailure error
}

type pastTurn struct {
	event    plugin.Event
	document turnDocument
}

type recalledPullRequest struct {
	pullRequest pullrequests.PullRequest
	onBoard     *plugin.ToolRow
	history     []plugin.Event
}

type recalledSession struct {
	key     string
	session agentsessions.Session
	live    bool
	history []plugin.Event
}

func (known recollection) liveSessionIDs() []string {
	if !known.sessionsKnown {
		return nil
	}
	ids := make([]string, len(known.sessions))
	for index, session := range known.sessions {
		ids[index] = session.ID
	}
	return ids
}

func (source recaller) rows(ctx context.Context, boardName string) ([]plugin.ToolRow, bool) {
	if source.readRows == nil {
		return nil, false
	}
	rows, loaded, err := source.readRows(ctx, boardName)
	return rows, loaded && err == nil
}

func (source recaller) recall(ctx context.Context, now time.Time, events, messages, ownTurns []plugin.Event) recollection {
	var known recollection
	sessionRows, sessionsKnown := source.rows(ctx, agentsessions.BoardName)
	known.sessionsKnown = sessionsKnown
	for _, row := range sessionRows {
		known.sessions = append(known.sessions, row.Row.(agentsessions.Row).Session)
	}
	if source.search == nil {
		return known
	}
	pullRequestRows, pullRequestsKnown := source.rows(ctx, pullrequests.BoardName)
	known.pullRequestsKnown = pullRequestsKnown
	known.pullRequests = pullRequestsOfTurn(pullRequestRows, events, messages)
	if excess := len(known.pullRequests) - recalledPullRequestLimit; excess > 0 {
		known.pullRequests = known.pullRequests[:recalledPullRequestLimit]
		known.pullRequestsLeftOut = excess
	}
	known.sessionHistories = sessionsOfTurn(known.sessions, events, known.pullRequests)

	reader := historyReader{search: source.search, listed: map[eventIdentity]bool{}, shownMessages: map[string]bool{}, ownTurns: ownTurns}
	for _, event := range slices.Concat(events, messages) {
		reader.listed[identityOf(event)] = true
	}
	known.conversation = reader.turns(plugin.EventQuery{Actors: []string{agentsessions.ActorPerson}, Since: now.Add(-conversationAge)}, conversationTurns)
	known.earlierTurns = reader.turns(plugin.EventQuery{}, earlierTurnCount)
	for index := range known.pullRequests {
		recalled := &known.pullRequests[index]
		recalled.history = reader.events(pullRequestEventCount,
			plugin.EventQuery{RowKeys: []string{recalled.pullRequest.URL}},
			plugin.EventQuery{Boards: []string{agentsessions.BoardName, pluginName}, Mentions: namesOf(recalled.pullRequest, pullRequestRows)},
		)
	}
	for index := range known.sessionHistories {
		recalled := &known.sessionHistories[index]
		queries := []plugin.EventQuery{{RowKeys: []string{recalled.key}}}
		if recalled.live {
			queries = append(queries, plugin.EventQuery{
				Boards: []string{agentsessions.BoardName}, RowKeys: []string{""},
				Mentions: []string{recalled.session.Name, recalled.session.ID},
			})
		}
		recalled.history = reader.events(sessionEventCount, queries...)
	}
	known.historyFailure = reader.failure
	return known
}

type eventIdentity struct {
	nanoseconds                  int64
	board, kind, rowKey, summary string
}

func identityOf(event plugin.Event) eventIdentity {
	return eventIdentity{nanoseconds: event.Time.UnixNano(), board: event.Board, kind: event.Kind, rowKey: event.RowKey, summary: event.Summary}
}

type historyReader struct {
	search        plugin.EventSearch
	ownTurns      []plugin.Event
	listed        map[eventIdentity]bool
	shownMessages map[string]bool
	failure       error
}

func (reader *historyReader) find(query plugin.EventQuery) []plugin.Event {
	if reader.failure != nil {
		return nil
	}
	found, err := reader.search(query)
	if err != nil {
		reader.failure = err
	}
	return found
}

func (reader *historyReader) newest(found []plugin.Event, limit int) []plugin.Event {
	slices.SortStableFunc(found, func(first, second plugin.Event) int { return second.Time.Compare(first.Time) })
	var kept []plugin.Event
	for _, event := range found {
		repeatsMessage := event.Kind == eventMessage && reader.shownMessages[event.Detail]
		if len(kept) == limit || reader.listed[identityOf(event)] || repeatsMessage {
			continue
		}
		reader.listed[identityOf(event)] = true
		kept = append(kept, event)
	}
	slices.Reverse(kept)
	return kept
}

func (reader *historyReader) events(limit int, queries ...plugin.EventQuery) []plugin.Event {
	var found []plugin.Event
	for _, query := range queries {
		query.Limit = limit + len(reader.listed)
		found = append(found, reader.find(query)...)
	}
	return reader.newest(found, limit)
}

func (reader *historyReader) turns(query plugin.EventQuery, limit int) []pastTurn {
	query.Boards, query.Kinds = []string{pluginName}, []string{eventTurn, eventFailed}
	query.Limit = limit + len(reader.listed)
	found := reader.find(query)
	for _, own := range reader.ownTurns {
		byActor := len(query.Actors) == 0 || slices.Contains(query.Actors, own.Actor)
		if byActor && !own.Time.Before(query.Since) {
			found = append(found, own)
		}
	}
	var past []pastTurn
	for _, event := range reader.newest(found, limit) {
		turn := pastTurn{event: event}
		_ = json.Unmarshal(event.Data, &turn.document)
		for _, message := range turn.document.Messages {
			reader.shownMessages[message] = true
		}
		if event.Kind == eventFailed {
			for _, woke := range turn.document.WokenBy {
				reader.listed[identityOf(plugin.Event{Time: woke.Time, Board: woke.Board, Kind: woke.Kind, RowKey: woke.RowKey, Summary: woke.Summary})] = true
			}
		}
		past = append(past, turn)
	}
	return past
}

func pullRequestsOfTurn(rows []plugin.ToolRow, events, messages []plugin.Event) []recalledPullRequest {
	var recalled []recalledPullRequest
	add := func(pullRequest pullrequests.PullRequest) {
		if pullRequest.URL == "" || slices.ContainsFunc(recalled, func(added recalledPullRequest) bool { return added.pullRequest.URL == pullRequest.URL }) {
			return
		}
		recalled = append(recalled, recalledPullRequest{pullRequest: pullRequest, onBoard: rowWithURL(rows, pullRequest.URL)})
	}
	var sessionReplies []string
	for _, event := range events {
		if event.Kind == agentsessions.EventSessionReply {
			sessionReplies = append(sessionReplies, event.Detail)
		}
		if row := rowWithURL(rows, event.RowKey); row != nil {
			add(pullRequestOf(*row))
		} else if event.Board == pullrequests.BoardName {
			departed, _ := event.Row.(pullrequests.Row)
			departed.PullRequest.URL = event.RowKey
			add(departed.PullRequest)
		}
	}
	for _, text := range append(textsOf(messages), sessionReplies...) {
		for _, row := range rows {
			pullRequest := pullRequestOf(row)
			if slices.ContainsFunc(namesOf(pullRequest, rows), func(name string) bool { return wholeword.Contains(text, name) }) {
				add(pullRequest)
			}
		}
	}
	return recalled
}

func pullRequestOf(row plugin.ToolRow) pullrequests.PullRequest {
	return row.Row.(pullrequests.Row).PullRequest
}

func rowWithURL(rows []plugin.ToolRow, url string) *plugin.ToolRow {
	index := slices.IndexFunc(rows, func(row plugin.ToolRow) bool { return pullRequestOf(row).URL == url })
	if index < 0 {
		return nil
	}
	return &rows[index]
}

func namesOf(pullRequest pullrequests.PullRequest, rows []plugin.ToolRow) []string {
	names := []string{pullRequest.URL}
	if pullRequest.Number == 0 {
		return names
	}
	short := "#" + strconv.Itoa(pullRequest.Number)
	names = append(names, pullRequest.Label(), pullRequest.Repository.Name+short)
	shared := slices.ContainsFunc(rows, func(row plugin.ToolRow) bool {
		other := pullRequestOf(row)
		return other.URL != pullRequest.URL && other.Number == pullRequest.Number
	})
	if !shared {
		names = append(names, short)
	}
	return names
}

func sessionsOfTurn(live []agentsessions.Session, events []plugin.Event, recalledPullRequests []recalledPullRequest) []recalledSession {
	var recalled []recalledSession
	add := func(key string, session agentsessions.Session, isLive bool) {
		if !slices.ContainsFunc(recalled, func(added recalledSession) bool { return added.key == key }) {
			recalled = append(recalled, recalledSession{key: key, session: session, live: isLive})
		}
	}
	keyOf := func(session agentsessions.Session) string { return agentsessions.Row{Session: session}.Key() }
	for _, event := range events {
		if event.Board != agentsessions.BoardName {
			continue
		}
		index := slices.IndexFunc(live, func(session agentsessions.Session) bool {
			return keyOf(session) == event.RowKey || event.RowKey == "" && strings.HasPrefix(event.Summary, session.Name+": ")
		})
		switch {
		case index >= 0:
			add(keyOf(live[index]), live[index], true)
		case event.RowKey != "":
			add(event.RowKey, agentsessions.Session{}, false)
		}
	}
	for _, about := range recalledPullRequests {
		if about.pullRequest.Number == 0 {
			continue
		}
		for _, session := range live {
			if session.WorksOnPullRequest(about.pullRequest) {
				add(keyOf(session), session, true)
			}
		}
	}
	return recalled
}
