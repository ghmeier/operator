package agentsessions

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/plugin"
)

func messageAction(provider combinedProvider, topicOf func(row plugin.Row) topic, chatting bool) plugin.Action {
	return plugin.Action{
		Key:     "c",
		Label:   "message session",
		Applies: hasSessions,
		Run: func(selection plugin.Selection) plugin.Effect {
			about := topicOf(selection.Row)
			return withSession(sessionsOf(selection), "Message which session?", "Nothing sent", func(session Session) plugin.Effect {
				if chatting && canChat(provider, session) {
					return openChatScreen(provider, selection, session, about)
				}
				return writeMessage(provider, selection, session, about.opening)
			})
		},
	}
}

func sessionsOf(selection plugin.Selection) matchedSessions {
	if row, isSession := selection.Row.(Row); isSession {
		return matchedSessions{row.Session}
	}
	sessions, _ := selection.Data(columnHeader).(matchedSessions)
	return sessions
}

func withSession(sessions matchedSessions, question, cancelled string, next func(session Session) plugin.Effect) plugin.Effect {
	if len(sessions) == 1 {
		return next(sessions[0])
	}
	labels := sessionLabels(sessions)
	return plugin.Effect{Choice: &plugin.Choice{
		Question: question,
		Options:  plugin.UnkeyedOptions(labels),
		Cancel:   func() plugin.Effect { return plugin.Effect{Notice: cancelled} },
		Pick: func(option string) plugin.Effect {
			if index := slices.Index(labels, option); index >= 0 {
				return next(sessions[index])
			}
			return plugin.Effect{}
		},
	}}
}

func sessionLabels(sessions matchedSessions) []string {
	withProvider := func(session Session) string { return sessionOption(session) + " (" + session.Provider + ")" }
	counts := map[string]int{}
	for _, session := range sessions {
		counts[sessionOption(session)]++
		counts[withProvider(session)]++
	}
	labels := make([]string, len(sessions))
	for index, session := range sessions {
		switch {
		case counts[sessionOption(session)] == 1:
			labels[index] = sessionOption(session)
		case counts[withProvider(session)] == 1:
			labels[index] = withProvider(session)
		default:
			labels[index] = sessionOption(session) + " (" + shortSessionID(session.ID) + ")"
		}
	}
	return labels
}

// Some session IDs begin with the time they were made, so sessions started together differ only further on.
func shortSessionID(id string) string {
	return id[max(len(id)-shortSessionIDLength, 0):]
}

const shortSessionIDLength = 8

func sendMessage(provider combinedProvider, session Session, text string) plugin.Effect {
	effect := plugin.Effect{
		Notice:  "Sending to " + session.Name + "…",
		Command: func() error { return provider.Send(session, text) },
	}
	effect.SuccessNotice = "Sent to " + session.Name
	if queuesMessages(provider, session) {
		effect.SuccessNotice = "Queued for " + session.Name
	}
	return effect
}

func sessionOption(session Session) string {
	if label := statusLabel(session); label != "" {
		return session.Name + " " + label
	}
	return session.Name
}

func writeMessage(provider combinedProvider, selection plugin.Selection, session Session, opening string) plugin.Effect {
	return editMessage(selection, opening, func(text string) tea.Cmd {
		return selection.Run(sendMessage(provider, session, text))
	})
}

func editMessage(selection plugin.Selection, opening string, send func(text string) tea.Cmd) plugin.Effect {
	return plugin.Effect{Edit: &plugin.Edit{
		Text: opening,
		Done: func(text string) tea.Cmd {
			if text == "" || text == strings.TrimSpace(opening) {
				return selection.Run(plugin.Effect{Notice: "Nothing sent"})
			}
			return send(text)
		},
	}}
}
