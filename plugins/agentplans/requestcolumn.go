package agentplans

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/requests"
)

func (settings settings) requestColumn() plugin.Column {
	column := linkedPlanColumn()
	column.Load = func(rows []plugin.Row) []plugin.Fetch {
		requestsByKey := map[string]requests.Request{}
		for _, row := range rows {
			if requestRow, isRequest := row.(requests.Row); isRequest {
				requestsByKey[row.Key()] = requestRow.Request
			}
		}
		if len(requestsByKey) == 0 {
			return nil
		}
		return []plugin.Fetch{fetchDocsNaming(settings.checkouts, requestsByKey)}
	}
	return column
}

func fetchDocsNaming(checkouts []checkout, requestsByKey map[string]requests.Request) plugin.Fetch {
	return func() (map[string]any, error) {
		listings := make([][]Doc, len(checkouts))
		failures := make([]error, len(checkouts))
		var group sync.WaitGroup
		for index, checkout := range checkouts {
			group.Go(func() {
				docs, err := checkout.docs()
				if err != nil {
					failures[index] = fmt.Errorf("%s: %w", checkout.name, err)
				}
				listings[index] = docs
			})
		}
		group.Wait()
		if !slices.Contains(failures, nil) {
			return nil, errors.Join(failures...)
		}
		everyCheckoutListed := errors.Join(failures...) == nil

		linked := map[string]any{}
		for key, request := range requestsByKey {
			var matching linkedDocs
			for index, checkout := range checkouts {
				for _, doc := range listings[index] {
					if namesRequest(request, checkout.name, doc) {
						matching = append(matching, linkedDoc{Doc: doc, Repository: checkout.name})
					}
				}
			}
			slices.SortStableFunc(matching, func(left, right linkedDoc) int { return cmp.Compare(right.Updated, left.Updated) })
			if len(matching) > 0 || everyCheckoutListed {
				linked[key] = matching
			}
		}
		return linked, nil
	}
}

func namesRequest(request requests.Request, repository string, doc Doc) bool {
	names := append([]string{doc.File, doc.Title}, doc.Tags...)
	for _, link := range doc.Links {
		names = append(names, link.Branch)
	}
	return slices.ContainsFunc(names, func(name string) bool { return request.IsNamedIn(repository, name) })
}
