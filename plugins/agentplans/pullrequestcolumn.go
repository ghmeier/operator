package agentplans

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

const planColumn = "Plan"

type linkedDoc struct {
	Doc
	Repository string
}

type linkedDocs []linkedDoc

func linkedPlanColumn() plugin.Column {
	return plugin.Column{
		Header:   planColumn,
		MinWidth: 10,
		MaxWidth: 30,
		Restore:  plugin.RestoreValues[linkedDocs],
		Cell: func(_ plugin.Row, data any) []ui.Segment {
			docs, loaded := data.(linkedDocs)
			if !loaded || len(docs) == 0 {
				return nil
			}
			segments := ui.PlainSegments(docs[0].Title)
			if rest := len(docs) - 1; rest > 0 {
				segments = append(segments, ui.Segment{Text: fmt.Sprintf(" +%d", rest), Style: ui.DimStyle})
			}
			return segments
		},
	}
}

func (settings settings) pullRequestColumn() plugin.Column {
	column := linkedPlanColumn()
	column.Group = func(row plugin.Row, data any) string {
		docs, _ := data.(linkedDocs)
		pullRequestRow, isPullRequest := row.(pullrequests.Row)
		if len(docs) == 0 || !isPullRequest {
			return ""
		}
		return cmp.Or(docs[0].Repository, pullRequestRow.PullRequest.Repository.Name) + "/" + docs[0].File
	}
	column.Load = func(rows []plugin.Row) []plugin.Fetch {
		var fetches []plugin.Fetch
		for _, checkout := range settings.checkouts {
			branches := map[string]string{}
			for _, row := range rows {
				pullRequestRow, isPullRequest := row.(pullrequests.Row)
				if isPullRequest && checkout.holds(pullRequestRow.PullRequest.Repository) {
					branches[row.Key()] = pullRequestRow.PullRequest.HeadBranch
				}
			}
			if len(branches) > 0 {
				fetches = append(fetches, checkout.fetchLinkedDocs(branches))
			}
		}
		return fetches
	}
	return column
}

func (checkout checkout) fetchLinkedDocs(branchesByKey map[string]string) plugin.Fetch {
	return func() (map[string]any, error) {
		docs, err := checkout.docs()
		if err != nil {
			return nil, err
		}
		linked := map[string]any{}
		for key, branch := range branchesByKey {
			var matching linkedDocs
			for _, doc := range docs {
				if slices.ContainsFunc(doc.Links, func(link Link) bool { return link.Branch == branch }) {
					matching = append(matching, linkedDoc{Doc: doc, Repository: checkout.name})
				}
			}
			if len(matching) > 0 {
				linked[key] = matching
			}
		}
		return linked, nil
	}
}
