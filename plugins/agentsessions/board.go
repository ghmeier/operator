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

func (row Row) Key() string { return row.Session.Provider + "/" + row.Session.ID }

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

func sessionsBoard(provider Provider, display plugin.Display) plugin.Board {
	return plugin.Board{
		Name:            BoardName,
		Title:           "Sessions",
		RowNoun:         "sessions",
		RefreshInterval: boardRefreshInterval,
		Display:         display,
		Load:            func() ([]plugin.Row, error) { return sessionRows(provider) },
		Restore:         plugin.RestoreRows[Row],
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

func sessionRows(provider Provider) ([]plugin.Row, error) {
	sessions, err := provider.Sessions()
	if err != nil {
		return nil, err
	}
	sortByLastActive(sessions)
	rows := make([]plugin.Row, len(sessions))
	for index, session := range sessions {
		rows[index] = Row{Session: session}
	}
	return rows, nil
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

func mentionsOf(session Session) []string {
	return append(pullRequestNames(session), documentNames(session)...)
}

func pullRequestNames(session Session) []string {
	names := make([]string, len(session.PullRequests))
	for index, reference := range session.PullRequests {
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
	for _, fact := range []string{fullStatus(session), session.Repository, session.Branch, session.URL} {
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
