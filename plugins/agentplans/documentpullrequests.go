package agentplans

import (
	"cmp"
	"fmt"
	"slices"
	"sync"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

const pullRequestsColumn = "Pull requests"

type documentChanges struct {
	PullRequests []pullrequests.PullRequest
	Branches     []Link
}

type pullRequestLookup struct {
	provider Provider
	mutex    sync.Mutex
	merged   map[lookupKey][]pullrequests.PullRequest
}

type lookupKey struct {
	directory string
	link      Link
}

func newPullRequestLookup(provider Provider) *pullRequestLookup {
	return &pullRequestLookup{provider: provider, merged: map[lookupKey][]pullrequests.PullRequest{}}
}

func (lookup *pullRequestLookup) pullRequests(directory, repository string, links []Link) (map[Link][]pullrequests.PullRequest, error) {
	found := map[Link][]pullrequests.PullRequest{}
	var unknown []Link
	lookup.mutex.Lock()
	for _, link := range links {
		if remembered, known := lookup.merged[lookupKey{directory, link}]; known {
			found[link] = remembered
		} else {
			unknown = append(unknown, link)
		}
	}
	lookup.mutex.Unlock()
	if len(unknown) == 0 {
		return found, nil
	}

	asked, err := lookup.provider.PullRequests(directory, repository, unknown)
	if err != nil {
		return nil, err
	}
	lookup.mutex.Lock()
	defer lookup.mutex.Unlock()
	for link, pullRequests := range asked {
		found[link] = pullRequests
		if len(pullRequests) > 0 && !slices.ContainsFunc(pullRequests, isOpen) {
			lookup.merged[lookupKey{directory, link}] = pullRequests
		}
	}
	return found, nil
}

func isOpen(pullRequest pullrequests.PullRequest) bool { return !pullRequest.Merged }

func (settings settings) documentPullRequestsColumn() plugin.Column {
	return plugin.Column{
		Header:  pullRequestsColumn,
		Restore: plugin.RestoreValues[documentChanges],
		Cell: func(row plugin.Row, data any) []ui.Segment {
			if changes, loaded := data.(documentChanges); loaded {
				pullRequests := changes.PullRequests
				shown := make([]shownPullRequest, len(pullRequests))
				for index, pullRequest := range pullRequests {
					shown[len(pullRequests)-1-index] = shownPullRequest{number: pullRequest.Number, merged: pullRequest.Merged}
				}
				return pullRequestSegments(shown)
			}
			numbers := row.(Row).Doc.PullRequestNumbers
			shown := make([]shownPullRequest, len(numbers))
			for index, number := range numbers {
				shown[index] = shownPullRequest{number: number}
			}
			return pullRequestSegments(shown)
		},
		Load: func(rows []plugin.Row) []plugin.Fetch {
			if settings.pullRequests == nil {
				return nil
			}
			rowsByCheckout := map[string][]Row{}
			for _, loaded := range rows {
				if row := loaded.(Row); len(row.Doc.Links) > 0 {
					rowsByCheckout[row.Checkout] = append(rowsByCheckout[row.Checkout], row)
				}
			}
			var fetches []plugin.Fetch
			for directory, checkoutRows := range rowsByCheckout {
				fetches = append(fetches, settings.fetchDocumentPullRequests(directory, checkoutRows))
			}
			return fetches
		},
	}
}

func (settings settings) fetchDocumentPullRequests(directory string, rows []Row) plugin.Fetch {
	return func() (map[string]any, error) {
		var links []Link
		for _, row := range rows {
			for _, link := range row.Doc.Links {
				if !slices.Contains(links, link) {
					links = append(links, link)
				}
			}
		}
		found, err := settings.pullRequests.pullRequests(directory, settings.repositoryAt(directory), links)
		if err != nil {
			return nil, err
		}
		history, readable := readBranchHistory(directory, links)
		values := make(map[string]any, len(rows))
		for _, row := range rows {
			pullRequests := documentPullRequestsOf(row.Doc, found)
			values[row.Key()] = documentChanges{
				PullRequests: pullRequests,
				Branches:     linkedBranchesWithoutPullRequest(row.Doc, pullRequests, history, readable),
			}
		}
		return values, nil
	}
}

func documentPullRequestsOf(doc Doc, found map[Link][]pullrequests.PullRequest) []pullrequests.PullRequest {
	pullRequests := []pullrequests.PullRequest{}
	for _, link := range doc.Links {
		for _, pullRequest := range found[link] {
			if !slices.ContainsFunc(pullRequests, func(listed pullrequests.PullRequest) bool { return listed.Number == pullRequest.Number }) {
				pullRequests = append(pullRequests, pullRequest)
			}
		}
	}
	slices.SortFunc(pullRequests, func(left, right pullrequests.PullRequest) int { return cmp.Compare(left.Number, right.Number) })
	return pullRequests
}

type shownPullRequest struct {
	number int
	merged bool
}

func pullRequestSegments(pullRequests []shownPullRequest) []ui.Segment {
	shown := pullRequests[:min(len(pullRequests), shownPullRequests)]
	var segments []ui.Segment
	for index, pullRequest := range shown {
		text := fmt.Sprintf("#%d", pullRequest.number)
		if index > 0 {
			text = " " + text
		}
		segment := ui.Segment{Text: text}
		if pullRequest.merged {
			segment.Style = ui.DimStyle
		}
		segments = append(segments, segment)
	}
	if rest := len(pullRequests) - len(shown); rest > 0 {
		segments = append(segments, ui.Segment{Text: fmt.Sprintf(" +%d", rest), Style: ui.DimStyle})
	}
	return segments
}
