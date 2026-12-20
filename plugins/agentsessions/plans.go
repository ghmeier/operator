package agentsessions

import (
	"cmp"
	"slices"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/agentplans"
)

func worksOnDocument(session Session, row agentplans.Row) bool {
	return slices.ContainsFunc(session.Documents, func(document DocumentReference) bool {
		return document.File == row.Doc.File && sameRepository(cmp.Or(document.Repository, session.Repository), row.Repository)
	})
}

func planColumn(provider Provider, mark string) plugin.Column {
	return sessionColumn(provider, mark, agentplans.StatusColumn, matchRows(worksOnDocument))
}

func planMessageAction(provider Provider) plugin.Action {
	return messageAction(provider, func(row plugin.Row) string {
		return row.(agentplans.Row).MessagePrefill()
	})
}
