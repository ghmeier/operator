package agentsessions

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

const BoardName = pluginName

const boardRefreshInterval = 30 * time.Second

type Row struct{ Session Session }

func (row Row) Key() string { return row.Session.key() }

func (session Session) key() string { return session.Provider + "/" + session.ID }

func (session Session) rowKey() string {
	if session.ID == "" || isMailbox(session.ID) {
		return ""
	}
	return session.key()
}

func (row Row) MessagePrefill() string {
	session := row.Session
	text := fmt.Sprintf("About agent session %s\nSession ID: %s\n", session.Name, session.ID)
	if session.Repository != "" {
		text += "Repository: " + session.Repository + "\n"
	}
	if session.Branch != "" {
		text += "Branch: " + session.Branch + "\n"
	}
	return text + "\n"
}

func sessionsBoard(provider combinedProvider, display plugin.Display) plugin.Board {
	return plugin.Board{
		Name:            BoardName,
		Title:           "Sessions",
		RowNoun:         "sessions",
		RefreshInterval: boardRefreshInterval,
		Display:         display,
		Load:            func() ([]plugin.Row, error) { return sessionRows(provider) },
		Restore:         plugin.RestoreRows[Row],
		Changes:         sessionChanges,
		Columns: []plugin.Column{
			plugin.TextColumn(columnHeader, 45, false, func(row plugin.Row) string { return row.(Row).Session.Name }),
			plugin.TextColumn("Status", 0, false, func(row plugin.Row) string { return fullStatus(row.(Row).Session) }),
			plugin.TextColumn("Active", 0, false, func(row plugin.Row) string { return ui.AgeText(row.(Row).Session.LastActive) }),
			plugin.TextColumn("Repository", 20, false, func(row plugin.Row) string { return row.(Row).Session.Repository }),
			plugin.TextColumn("Branch", 24, false, func(row plugin.Row) string { return row.(Row).Session.Branch }),
			plugin.TextColumn("Mentions", 0, true, func(row plugin.Row) string { return strings.Join(mentionsOf(row.(Row).Session), ", ") }),
		},
		Actions: []plugin.Action{{Key: "enter", Label: "view", Run: viewSession}},
		Facets: []plugin.Facet{
			{Title: "Repositories", OptionsFromRows: true, Value: func(row plugin.Row) string { return row.(Row).Session.Repository }},
			{Title: "Status", OptionsFromRows: true, Value: func(row plugin.Row) string { return fullStatus(row.(Row).Session) }},
		},
	}
}

func sessionRows(provider combinedProvider) ([]plugin.Row, error) {
	answer, err := provider.answeredSessions()
	if err != nil {
		return nil, err
	}
	sessions := answer.sessions
	sortByLastActive(sessions)
	rows := make([]plugin.Row, len(sessions))
	for index, session := range sessions {
		rows[index] = Row{Session: session}
	}
	return rows, answer.failures
}

func sessionChanges(previous, current plugin.Row) []plugin.Event {
	row, listed := current.(Row)
	if !listed || row.Session.Status != StatusBlocked {
		return nil
	}
	if before, known := previous.(Row); known && before.Session.Status == StatusBlocked {
		return nil
	}
	return []plugin.Event{{
		RowKey: row.Key(), Row: row, Kind: EventSessionBlocked,
		Summary: row.Session.Name + ": " + waitsFor(row.Session), Detail: "Session ID: " + row.Session.ID,
	}}
}

func sortByLastActive(sessions []Session) {
	slices.SortStableFunc(sessions, func(first, second Session) int { return second.LastActive.Compare(first.LastActive) })
}

func fullStatus(session Session) string {
	if session.Limited {
		return "limited"
	}
	return string(session.Status)
}

func waitsFor(session Session) string {
	if session.WaitingFor == "" {
		return "waits for the user"
	}
	return "waits for the user: " + session.WaitingFor
}

func standingOf(session Session) string {
	if session.Status == StatusBlocked {
		return waitsFor(session)
	}
	return fullStatus(session)
}

func mentionsOf(session Session) []string {
	return append(pullRequestNames(session.PullRequests), documentNames(session)...)
}

func pullRequestNames(references []PullRequestReference) []string {
	names := make([]string, len(references))
	for index, reference := range references {
		names[index] = fmt.Sprintf("%s#%d", reference.Repository, reference.Number)
	}
	return names
}

func documentNames(session Session) []string {
	names := make([]string, len(session.Documents))
	for index, reference := range session.Documents {
		names[index] = reference.String()
	}
	return names
}

func viewSession(selection plugin.Selection) plugin.Effect {
	session := selection.Row.(Row).Session
	var facts []string
	for _, fact := range []string{standingOf(session), session.Repository, session.Branch, session.URL} {
		if fact != "" {
			facts = append(facts, fact)
		}
	}
	body := strings.Join(facts, " · ")
	if mentions := mentionsOf(session); len(mentions) > 0 {
		body += "\n\n## Mentions\n\n- " + strings.Join(mentions, "\n- ")
	}
	if session.LastReply.Text != "" {
		body += "\n\n## Last reply\n\n" + session.LastReply.Text
	}
	return plugin.Effect{Screen: plugin.NewDetailScreen(selection, session.Name, body)}
}

func sessionTopic(plugin.Row) topic { return topic{} }

func sessionHandoff(_ plugin.Row, limited Session) handoffSubject {
	return handoffSubject{
		sessionName: limited.Name, checkout: limited.Directory, branch: limited.Branch,
		pullRequest: firstPullRequestOf(limited), plan: firstPlanOf(limited),
	}
}
