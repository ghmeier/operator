package agentsessions

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/plugin"
)

func messageAction(provider Provider, topicOf func(row plugin.Row) topic, chatting bool) plugin.Action {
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
	labels := make([]string, len(sessions))
	for index, session := range sessions {
		labels[index] = sessionOption(session)
	}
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

func sendMessage(provider Provider, session Session, text string) plugin.Effect {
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

func writeMessage(provider Provider, selection plugin.Selection, session Session, opening string) plugin.Effect {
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
