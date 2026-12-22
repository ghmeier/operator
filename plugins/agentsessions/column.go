package agentsessions

import (
	"slices"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

const columnHeader = "Session"

type matcher func(session Session) bool

type matchedSessions []Session

func markOf(session Session, mark string) string {
	if session.Limited {
		return mark + "⛔"
	}
	switch session.Status {
	case StatusBusy:
		return mark + "⚡"
	case StatusBlocked:
		return mark + "❗"
	}
	return mark
}

func sessionColumn(provider combinedProvider, mark, within string, matchersFor func(rows []plugin.Row) map[string]matcher) plugin.Column {
	return plugin.Column{
		Header:  columnHeader,
		Within:  within,
		Restore: plugin.RestoreValues[matchedSessions],
		Cell: func(_ plugin.Row, data any) []ui.Segment {
			sessions, loaded := data.(matchedSessions)
			if !loaded || len(sessions) == 0 {
				return nil
			}
			shown := markOf(sessions[0], mark)
			if shown == "" {
				return nil
			}
			return ui.PlainSegments(shown)
		},
		Load: func(rows []plugin.Row) []plugin.Fetch {
			matchers := matchersFor(rows)
			if len(matchers) == 0 {
				return nil
			}
			return []plugin.Fetch{func() (map[string]any, error) { return matchingSessions(provider, matchers) }}
		},
	}
}

func matchRows[Row plugin.Row](works func(Session, Row) bool) func([]plugin.Row) map[string]matcher {
	return func(rows []plugin.Row) map[string]matcher {
		matchers := map[string]matcher{}
		for _, row := range rows {
			if typed, isType := row.(Row); isType {
				matchers[row.Key()] = func(session Session) bool { return works(session, typed) }
			}
		}
		return matchers
	}
}

func matchingSessions(provider combinedProvider, matchers map[string]matcher) (map[string]any, error) {
	sessions, everyProviderAnswered, err := provider.answeredSessions()
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(sessions, func(first, second Session) int { return second.LastActive.Compare(first.LastActive) })
	matched := map[string]any{}
	for key, matches := range matchers {
		var found matchedSessions
		for _, session := range sessions {
			if matches(session) {
				found = append(found, session)
			}
		}
		if len(found) > 0 || everyProviderAnswered {
			matched[key] = found
		}
	}
	return matched, nil
}

func statusLabel(session Session) string {
	if session.Limited {
		return "limited"
	}
	if session.Status == StatusIdle || session.Status == StatusUnknown {
		return ""
	}
	return string(session.Status)
}
