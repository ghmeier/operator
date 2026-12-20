package agentsessions

import (
	"slices"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

func worksOnPullRequest(session Session, pullRequest pullrequests.PullRequest) bool {
	repository := pullRequest.Repository.FullName()
	if slices.Contains(session.PullRequests, PullRequestReference{Repository: repository, Number: pullRequest.Number}) {
		return true
	}
	return session.Branch != "" && session.Branch == pullRequest.HeadBranch && sameRepository(session.Repository, repository)
}

func pullRequestColumn(provider Provider, mark string) plugin.Column {
	return sessionColumn(provider, mark, pullrequests.StateColumn, matchRows(func(session Session, row pullrequests.Row) bool {
		return worksOnPullRequest(session, row.PullRequest)
	}))
}

func pullRequestMessageAction(provider Provider) plugin.Action {
	return messageAction(provider, func(row plugin.Row) string {
		return row.(pullrequests.Row).PullRequest.MessagePrefill()
	})
}

func commentAction(provider Provider) plugin.Action {
	return plugin.Action{
		Key:     "s",
		Takes:   pullrequests.CommentKind,
		Label:   "send to agent session",
		Applies: hasSessions,
		Run: func(selection plugin.Selection) plugin.Effect {
			comment, isComment := selection.Value.(pullrequests.Comment)
			if !isComment {
				return plugin.Effect{Notice: "Nothing sent: this is not a comment"}
			}
			text := comment.Message()
			return withSession(sessionsOf(selection), "Send to which session?", "Nothing sent", func(session Session) plugin.Effect {
				return sendMessage(provider, session, text)
			})
		},
	}
}

func hasSessions(selection plugin.Selection) bool {
	return len(sessionsOf(selection)) > 0
}
