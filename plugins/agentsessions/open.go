package agentsessions

import (
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

func openAction(key string) plugin.Action {
	return plugin.Action{
		Key:     key,
		Label:   "open session",
		Applies: func(selection plugin.Selection) bool { return len(withPages(sessionsOf(selection))) > 0 },
		Run: func(selection plugin.Selection) plugin.Effect {
			return withSession(withPages(sessionsOf(selection)), "Open which session?", "Nothing opened", func(session Session) plugin.Effect {
				return plugin.Effect{
					Notice:        "Opening " + session.Name + "…",
					Command:       func() error { return shell.OpenURL(session.URL) },
					SuccessNotice: "Opened " + session.Name,
				}
			})
		},
	}
}

func withPages(sessions matchedSessions) matchedSessions {
	var found matchedSessions
	for _, session := range sessions {
		if session.URL != "" {
			found = append(found, session)
		}
	}
	return found
}
