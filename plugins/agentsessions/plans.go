package agentsessions

import (
	"cmp"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/repositoryname"
	"github.com/ghmeier/operator/plugins/agentplans"
)

func worksOnDocument(session Session, row agentplans.Row) bool {
	return slices.ContainsFunc(session.Documents, func(document DocumentReference) bool {
		return document.File == row.Doc.File && repositoryname.Same(cmp.Or(document.Repository, session.Repository), row.Repository)
	})
}

func documentHandoff(row plugin.Row, limited Session) handoffSubject {
	planRow := row.(agentplans.Row)
	return handoffSubject{
		sessionName: path.Base(planRow.Repository) + "-" + strings.TrimSuffix(filepath.Base(planRow.Doc.File), ".md"),
		checkout:    planRow.Checkout,
		branch:      limited.Branch,
		pullRequest: firstPullRequestOf(limited),
		plan:        planRow.Location,
	}
}

func planColumn(provider combinedProvider, mark string) plugin.Column {
	return sessionColumn(provider, mark, agentplans.StatusColumn, matchRows(worksOnDocument))
}
