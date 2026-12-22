package agentplans

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/requests"
)

func (settings settings) requestColumn() plugin.Column {
	column := linkedPlanColumn()
	column.Load = func(rows []plugin.Row) []plugin.Fetch {
		var listed []requests.Request
		for _, row := range rows {
			if requestRow, isRequest := row.(requests.Row); isRequest {
				listed = append(listed, requestRow.Request)
			}
		}
		if len(listed) == 0 {
			return nil
		}
		return []plugin.Fetch{fetchDocsAbout(settings.checkouts, listed)}
	}
	return column
}

func fetchDocsAbout(checkouts []checkout, listed []requests.Request) plugin.Fetch {
	return func() (map[string]any, error) {
		linksByCheckout := make([]requestLinks, len(checkouts))
		failures := make([]error, len(checkouts))
		var group sync.WaitGroup
		for index, checkout := range checkouts {
			group.Go(func() {
				docs, err := checkout.docs()
				if err != nil {
					failures[index] = fmt.Errorf("%s: %w", checkout.name, err)
					return
				}
				linksByCheckout[index] = checkout.linkRequests(docs, listed)
			})
		}
		group.Wait()
		if !slices.Contains(failures, nil) {
			return nil, errors.Join(failures...)
		}
		everyCheckoutListed := errors.Join(failures...) == nil

		linked := map[string]any{}
		for _, request := range listed {
			key := requests.Row{Request: request}.Key()
			var naming, mentioning linkedDocs
			for _, links := range linksByCheckout {
				naming = append(naming, links.naming[key]...)
				mentioning = append(mentioning, links.mentioning[key]...)
			}
			if docs := append(latestFirst(naming), latestFirst(mentioning)...); len(docs) > 0 || everyCheckoutListed {
				linked[key] = docs
			}
		}
		return linked, nil
	}
}

func latestFirst(docs linkedDocs) linkedDocs {
	slices.SortStableFunc(docs, func(left, right linkedDoc) int { return cmp.Compare(right.Updated, left.Updated) })
	return docs
}

type requestLinks struct {
	naming     map[string]linkedDocs
	mentioning map[string]linkedDocs
}

func (checkout checkout) linkRequests(docs []Doc, listed []requests.Request) requestLinks {
	links := requestLinks{naming: map[string]linkedDocs{}, mentioning: map[string]linkedDocs{}}
	for _, doc := range docs {
		linked := linkedDoc{Doc: doc, Repository: checkout.name}
		var unnamed []requests.Request
		for _, request := range listed {
			if namesRequest(request, checkout.name, doc) {
				key := requests.Row{Request: request}.Key()
				links.naming[key] = append(links.naming[key], linked)
			} else {
				unnamed = append(unnamed, request)
			}
		}
		body, err := os.ReadFile(checkout.documents.Path(checkout.path, doc))
		if err != nil {
			continue
		}
		for _, request := range requests.MentionedIn(checkout.name, withoutFrontMatter(string(body)), unnamed) {
			key := requests.Row{Request: request}.Key()
			links.mentioning[key] = append(links.mentioning[key], linked)
		}
	}
	return links
}

func namesRequest(request requests.Request, repository string, doc Doc) bool {
	names := append([]string{doc.File, doc.Title}, doc.Tags...)
	for _, link := range doc.Links {
		names = append(names, link.Branch)
	}
	return slices.ContainsFunc(names, func(name string) bool { return request.IsNamedIn(repository, name) })
}
