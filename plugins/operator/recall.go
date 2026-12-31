package operator

import (
	"context"
	"encoding/json"
	"errors"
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

	recalledPullRequestLimit  = 10
	pullRequestEventCount     = 15
	sessionEventCount         = 8
	failedTurnsBeforeGivingUp = 3
	sentMessageCount          = 10
	skippedIdleTurnAllowance  = 50
)

var rowReadLimit = 10 * time.Second

func messageKinds() []string {
	return []string{agentsessions.EventSessionMessage, agentsessions.EventSessionStarted, eventMessage}
}

type recaller struct {
	readRows func(ctx context.Context, boardName string) ([]plugin.ToolRow, bool, error)
	search   plugin.EventSearch
	waiting  func() []plugin.Event
	readOnly func(name string) bool
}

type recollection struct {
	rowsTimedOut  bool
	sessionsKnown bool
	sessions      []agentsessions.Session

	conversation pastTurns
	earlierTurns pastTurns
	unfinished   []unfinishedMessage
	givenUp      []unfinishedMessage

	pullRequestsKnown   bool
	pullRequests        []recalledPullRequest
	pullRequestsLeftOut int
	sessionHistories    []recalledSession

	historyFailure error
	acting         func(uses []ToolUse) []ToolUse
}

type pastTurns struct {
	turns []pastTurn
	older bool
}

type recalledHistory struct {
	events        []plugin.Event
	olderMessages bool
	olderEvents   bool
}

type pastTurn struct {
	event    plugin.Event
	document turnDocument
	followed bool
}

type unfinishedMessage struct {
	event    plugin.Event
	acted    []ToolUse
	failures int
}

func (known recollection) unfinishedEvents() []plugin.Event {
	events := make([]plugin.Event, len(known.unfinished))
	for index, unfinished := range known.unfinished {
		events[index] = unfinished.event
	}
	return events
}

func actingOnly(uses []ToolUse, readOnly func(name string) bool) []ToolUse {
	return slices.DeleteFunc(slices.Clone(uses), func(use ToolUse) bool { return readOnly != nil && readOnly(use.Name) })
}

func (source recaller) acting(uses []ToolUse) []ToolUse {
	return actingOnly(uses, source.readOnly)
}

type recalledPullRequest struct {
	pullRequest pullrequests.PullRequest
	onBoard     *plugin.ToolRow
	history     recalledHistory
}

type recalledSession struct {
	key     string
	session agentsessions.Session
	live    bool
	history recalledHistory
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

func (source recaller) rows(ctx context.Context, boardName string) (rows []plugin.ToolRow, loaded, timedOut bool) {
	if source.readRows == nil {
		return nil, false, false
	}
	rows, loaded, err := source.readRows(ctx, boardName)
	return rows, loaded && err == nil, errors.Is(err, context.DeadlineExceeded)
}

func (source recaller) recall(ctx context.Context, takenAt time.Time, events, messages, ownTurns []plugin.Event) recollection {
	var known recollection
	reading, stopReading := context.WithTimeout(ctx, rowReadLimit)
	defer stopReading()
	sessionRows, sessionsKnown, timedOut := source.rows(reading, agentsessions.BoardName)
	known.sessionsKnown, known.rowsTimedOut = sessionsKnown, timedOut
	for _, row := range sessionRows {
		known.sessions = append(known.sessions, row.Row.(agentsessions.Row).Session)
	}
	if source.search == nil {
		return known
	}
	pullRequestRows, pullRequestsKnown, timedOut := source.rows(reading, pullrequests.BoardName)
	known.pullRequestsKnown, known.rowsTimedOut = pullRequestsKnown, known.rowsTimedOut || timedOut

	reader := historyReader{search: source.search, until: takenAt, listed: map[eventIdentity]bool{}, shownMessages: map[string]bool{}, ownTurns: ownTurns, acting: source.acting}
	for _, event := range slices.Concat(events, messages) {
		reader.listed[identityOf(event)] = true
	}
	since := takenAt.Add(-conversationAge)
	known.acting = source.acting
	reader.lastFinished = reader.newestFinished()
	for _, message := range reader.unfinished(since) {
		if message.failures >= failedTurnsBeforeGivingUp {
			known.givenUp = append(known.givenUp, message)
		} else {
			known.unfinished = append(known.unfinished, message)
		}
	}
	asked := slices.Concat(messages, known.unfinishedEvents())
	known.pullRequests = pullRequestsOfTurn(pullRequestRows, events, asked)
	if excess := len(known.pullRequests) - recalledPullRequestLimit; excess > 0 {
		known.pullRequests = known.pullRequests[:recalledPullRequestLimit]
		known.pullRequestsLeftOut = excess
	}
	known.sessionHistories = sessionsOfTurn(known.sessions, events, asked, known.pullRequests)
	known.conversation = reader.turns(plugin.EventQuery{Kinds: []string{eventTurn}, Actors: []string{agentsessions.ActorPerson}, Since: since}, conversationTurns)
	known.earlierTurns = reader.turns(plugin.EventQuery{Kinds: []string{eventTurn, eventFailed}}, earlierTurnCount)
	for index := range known.pullRequests {
		recalled := &known.pullRequests[index]
		recalled.history = reader.history(pullRequestEventCount,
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
		recalled.history = reader.history(sessionEventCount, queries...)
	}
	known.historyFailure = reader.failure
	if source.waiting != nil {
		known.leaveOut(source.waiting())
	}
	return known
}

func (known *recollection) leaveOut(waiting []plugin.Event) {
	queued := map[eventIdentity]bool{}
	for _, event := range waiting {
		queued[identityOf(event)] = true
	}
	isQueued := func(event plugin.Event) bool { return queued[identityOf(event)] }
	for index := range known.pullRequests {
		known.pullRequests[index].history.events = slices.DeleteFunc(known.pullRequests[index].history.events, isQueued)
	}
	for index := range known.sessionHistories {
		known.sessionHistories[index].history.events = slices.DeleteFunc(known.sessionHistories[index].history.events, isQueued)
	}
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
	until         time.Time
	ownTurns      []plugin.Event
	listed        map[eventIdentity]bool
	shownMessages map[string]bool
	acting        func(uses []ToolUse) []ToolUse
	lastFinished  time.Time
	failure       error
}

func (reader *historyReader) find(query plugin.EventQuery) []plugin.Event {
	if reader.failure != nil {
		return nil
	}
	query.Until = reader.until
	found, err := reader.search(query)
	if err != nil {
		reader.failure = err
	}
	return found
}

func (reader *historyReader) newest(found []plugin.Event, limit int) (kept []plugin.Event, older bool) {
	slices.SortStableFunc(found, func(first, second plugin.Event) int { return second.Time.Compare(first.Time) })
	for _, event := range found {
		repeatsMessage := event.Kind == eventMessage && reader.shownMessages[event.Detail]
		if reader.listed[identityOf(event)] || repeatsMessage || isIdle(event) {
			continue
		}
		if len(kept) == limit {
			older = true
			break
		}
		reader.listed[identityOf(event)] = true
		kept = append(kept, event)
	}
	slices.Reverse(kept)
	return kept, older
}

func (reader *historyReader) limitFor(shown int) int {
	return shown + len(reader.listed) + 1 + skippedIdleTurnAllowance
}

func (reader *historyReader) events(limit int, queries []plugin.EventQuery, narrow func(query *plugin.EventQuery)) ([]plugin.Event, bool) {
	var found []plugin.Event
	for _, query := range queries {
		narrow(&query)
		query.Limit = reader.limitFor(limit)
		found = append(found, reader.find(query)...)
	}
	return reader.newest(found, limit)
}

func (reader *historyReader) history(limit int, queries ...plugin.EventQuery) recalledHistory {
	sent, olderMessages := reader.events(sentMessageCount, queries, func(query *plugin.EventQuery) { query.Kinds = messageKinds() })
	others, olderEvents := reader.events(limit, queries, func(query *plugin.EventQuery) { query.ExceptKinds = messageKinds() })
	all := append(sent, others...)
	slices.SortStableFunc(all, func(first, second plugin.Event) int { return first.Time.Compare(second.Time) })
	return recalledHistory{events: all, olderMessages: olderMessages, olderEvents: olderEvents}
}

func (reader *historyReader) unfinished(since time.Time) []unfinishedMessage {
	found := reader.find(plugin.EventQuery{Boards: []string{pluginName}, Kinds: []string{eventMessage}, Since: since})
	open := slices.DeleteFunc(found, func(message plugin.Event) bool { return reader.listed[identityOf(message)] })
	if len(open) == 0 {
		return nil
	}
	slices.SortStableFunc(open, func(first, second plugin.Event) int { return second.Time.Compare(first.Time) })
	turns := reader.turnsSince(open[len(open)-1].Time)
	for _, turn := range turns {
		if turn.Kind == eventTurn {
			open = withoutAnswered(open, turn)
		}
	}
	if reader.failure != nil {
		return nil
	}
	slices.Reverse(open)
	unfinished := make([]unfinishedMessage, len(open))
	for index, message := range open {
		reader.listed[identityOf(message)] = true
		reader.shownMessages[message.Detail] = true
		unfinished[index] = reader.afterFailures(message, turns)
	}
	return unfinished
}

func (reader *historyReader) turnsSince(since time.Time) []plugin.Event {
	turns := reader.find(plugin.EventQuery{Boards: []string{pluginName}, Kinds: []string{eventTurn, eventFailed}, Since: since})
	turns = withoutRepeats(append(turns, reader.ownTurns...))
	slices.SortStableFunc(turns, func(first, second plugin.Event) int { return first.Time.Compare(second.Time) })
	return turns
}

func (reader *historyReader) afterFailures(message plugin.Event, turns []plugin.Event) unfinishedMessage {
	unfinished := unfinishedMessage{event: message}
	for _, turn := range turns {
		var document turnDocument
		_ = json.Unmarshal(turn.Data, &document)
		if turn.Kind == eventFailed && !turn.Time.Before(message.Time) && slices.Contains(document.Messages, message.Detail) {
			unfinished.acted = append(unfinished.acted, reader.acting(document.ToolUses)...)
			if !document.UsageLimited {
				unfinished.failures++
			}
		}
	}
	return unfinished
}

func (reader *historyReader) newestFinished() time.Time {
	found := reader.find(plugin.EventQuery{Boards: []string{pluginName}, Kinds: []string{eventTurn}, Limit: 1})
	var newest time.Time
	for _, turn := range append(found, reader.ownTurns...) {
		if turn.Kind == eventTurn && turn.Time.After(newest) && !turn.Time.After(reader.until) {
			newest = turn.Time
		}
	}
	return newest
}

func withoutRepeats(events []plugin.Event) []plugin.Event {
	seen := map[eventIdentity]bool{}
	return slices.DeleteFunc(events, func(event plugin.Event) bool {
		repeated := seen[identityOf(event)]
		seen[identityOf(event)] = true
		return repeated
	})
}

func withoutAnswered(open []plugin.Event, turn plugin.Event) []plugin.Event {
	before := func(message plugin.Event) bool { return !message.Time.After(turn.Time) }
	if savedByAnEarlierVersion := len(turn.Data) == 0; savedByAnEarlierVersion {
		return slices.DeleteFunc(open, before)
	}
	var document turnDocument
	_ = json.Unmarshal(turn.Data, &document)
	for _, text := range document.Messages {
		index := slices.IndexFunc(open, func(message plugin.Event) bool { return message.Detail == text && before(message) })
		if index >= 0 {
			open = slices.Delete(open, index, index+1)
		}
	}
	return open
}

func (reader *historyReader) turns(query plugin.EventQuery, limit int) pastTurns {
	query.Boards = []string{pluginName}
	query.Limit = reader.limitFor(limit)
	found := reader.find(query)
	for _, own := range reader.ownTurns {
		byActor := len(query.Actors) == 0 || slices.Contains(query.Actors, own.Actor)
		if byActor && slices.Contains(query.Kinds, own.Kind) && !own.Time.Before(query.Since) && !own.Time.After(reader.until) {
			found = append(found, own)
		}
	}
	events, older := reader.newest(withoutRepeats(found), limit)
	past := pastTurns{older: older}
	for _, event := range events {
		turn := pastTurn{event: event, followed: reader.lastFinished.After(event.Time)}
		_ = json.Unmarshal(event.Data, &turn.document)
		if event.Kind == eventFailed {
			turn.document.Messages = nil
			turn.document.ToolUses = reader.acting(turn.document.ToolUses)
			for _, woke := range turn.document.WokenBy {
				reader.listed[identityOf(plugin.Event{Time: woke.Time, Board: woke.Board, Kind: woke.Kind, RowKey: woke.RowKey, Summary: woke.Summary})] = true
			}
		}
		for _, message := range turn.document.Messages {
			reader.shownMessages[message] = true
		}
		past.turns = append(past.turns, turn)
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

func sessionsOfTurn(live []agentsessions.Session, events, messages []plugin.Event, recalledPullRequests []recalledPullRequest) []recalledSession {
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
	for _, session := range live {
		if slices.ContainsFunc(messages, func(message plugin.Event) bool {
			return wholeword.Contains(message.Detail, session.ID) || wholeword.Contains(message.Detail, session.Name)
		}) {
			add(keyOf(session), session, true)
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
