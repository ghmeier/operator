package agentsessions

import (
	"fmt"
	"os"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
)

const handoffReplyLimit = 1500

type handoffSubject struct {
	sessionName string
	repository  string
	checkout    string
	branch      string
	pullRequest string
	plan        string
}

func handoffAction(provider combinedProvider, starter *sessionStarter, subjectOf func(row plugin.Row, limited Session) handoffSubject) plugin.Action {
	return plugin.Action{
		Key:   "H",
		Label: "hand off session",
		Applies: func(selection plugin.Selection) bool {
			_, _, offered := handoffOf(provider, selection)
			return offered
		},
		Run: func(selection plugin.Selection) plugin.Effect {
			limited, target, offered := handoffOf(provider, selection)
			if !offered {
				return plugin.Effect{}
			}
			subject := subjectOf(selection.Row, limited)
			return plugin.Effect{
				Confirm:       fmt.Sprintf("Hand off %q from %s to %s?", limited.Name, limited.Provider, target),
				Notice:        fmt.Sprintf("Handing off %s to %s…", limited.Name, target),
				Command:       func() error { return starter.handOff(limited, target, subject) },
				SuccessNotice: fmt.Sprintf("Started a %s session for %s", target, limited.Name),
			}
		},
	}
}

func handoffOf(provider combinedProvider, selection plugin.Selection) (limited Session, target string, offered bool) {
	sessions := sessionsOf(selection)
	if len(sessions) == 0 || !sessions[0].Limited {
		return Session{}, "", false
	}
	target, offered = provider.handoffProvider(sessions[0])
	return sessions[0], target, offered
}

func (starter *sessionStarter) handOff(limited Session, providerName string, subject handoffSubject) error {
	if len(starter.windowCommand) == 0 {
		return fmt.Errorf("set [%s] window_command to the command that opens a terminal window", pluginName)
	}
	cooldownKey := "handoff\n" + limited.Provider + "\n" + limited.ID
	if startedAt, recent := starter.claim(cooldownKey); recent {
		return fmt.Errorf("opr handed off %s at %s, and the new session may still be starting", limited.Name, startedAt.Format("15:04"))
	}
	target := startTarget{
		provider:     providerName,
		repository:   subject.repository,
		checkout:     checkoutOfHandoff(limited, subject),
		sessionName:  handOffSessionName(subject.sessionName, providerName),
		subject:      limited.Name,
		introduction: "to continue the work of " + limited.Provider + " session " + limited.Name,
		result:       map[string]any{},
	}
	if _, err := starter.start(target, handoffPrompt(limited, subject)); err != nil {
		starter.release(cooldownKey)
		return err
	}
	return nil
}

func handOffSessionName(sessionName, providerName string) string {
	return sessionName + "-" + providerName
}

func checkoutOfHandoff(limited Session, subject handoffSubject) string {
	if info, err := os.Stat(limited.Directory); limited.Directory != "" && err == nil && info.IsDir() {
		return limited.Directory
	}
	return subject.checkout
}

func handoffPrompt(limited Session, subject handoffSubject) string {
	lines := []string{fmt.Sprintf("Another agent, %s, was working on this and stopped because it reached its usage limit. Continue its work.", limited.Provider)}
	if subject.branch != "" {
		lines = append(lines, "Branch: "+subject.branch+" (check it out if it is not the current branch)")
	}
	if subject.pullRequest != "" {
		lines = append(lines, "Pull request: "+subject.pullRequest)
	}
	if subject.plan != "" {
		lines = append(lines, "Plan: "+subject.plan)
	}
	if reply := strings.TrimSpace(limited.LastReply.Text); reply != "" {
		if runes := []rune(reply); len(runes) > handoffReplyLimit {
			reply = string(runes[:handoffReplyLimit]) + "…"
		}
		lines = append(lines, "", "Its last reply:", reply)
	}
	return strings.Join(lines, "\n")
}

func firstPlanOf(limited Session) string {
	if len(limited.Documents) == 0 {
		return ""
	}
	return limited.Documents[0].String()
}

func firstPullRequestOf(limited Session) string {
	if len(limited.WorksOn) == 0 {
		return ""
	}
	reference := limited.WorksOn[0]
	return fmt.Sprintf("%s#%d", reference.Repository, reference.Number)
}
