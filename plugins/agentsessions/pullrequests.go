package agentsessions

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/repositoryname"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

func worksOnPullRequest(session Session, pullRequest pullrequests.PullRequest) bool {
	repository := pullRequest.Repository.FullName()
	if slices.ContainsFunc(session.WorksOn, func(reference PullRequestReference) bool {
		return reference.Number == pullRequest.Number && strings.EqualFold(reference.Repository, repository)
	}) {
		return true
	}
	if slices.ContainsFunc(session.ClaimedBranches, func(claimed BranchReference) bool {
		return claimed.Branch == pullRequest.HeadBranch && repositoryname.Same(claimed.Repository, repository)
	}) {
		return true
	}
	name := pullRequestSessionName(pullRequest)
	onHeadBranch := session.Branch != "" && session.Branch == pullRequest.HeadBranch
	namedForIt := session.Name == name || session.Name == handOffSessionName(name, session.Provider)
	return (onHeadBranch || namedForIt) && repositoryname.Same(session.Repository, repository)
}

func (session Session) WorksOnPullRequest(pullRequest pullrequests.PullRequest) bool {
	return worksOnPullRequest(session, pullRequest)
}

func (session Session) WorkNames() []string {
	return append(pullRequestNames(session.WorksOn), documentNames(session)...)
}

func pullRequestSessionName(pullRequest pullrequests.PullRequest) string {
	return fmt.Sprintf("%s-%d", pullRequest.Repository.Name, pullRequest.Number)
}

func pullRequestColumn(provider combinedProvider, mark string) plugin.Column {
	return sessionColumn(provider, mark, pullrequests.StateColumn, matchRows(func(session Session, row pullrequests.Row) bool {
		return worksOnPullRequest(session, row.PullRequest)
	}))
}

func pullRequestHandoff(row plugin.Row, limited Session) handoffSubject {
	pullRequestRow := row.(pullrequests.Row)
	pullRequest := pullRequestRow.PullRequest
	return handoffSubject{
		sessionName: pullRequestSessionName(pullRequest),
		repository:  pullRequest.Repository.FullName(),
		checkout:    pullRequestRow.Checkout,
		branch:      pullRequest.HeadBranch,
		pullRequest: pullRequest.URL,
		plan:        firstPlanOf(limited),
	}
}

func commentAction(provider combinedProvider) plugin.Action {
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
