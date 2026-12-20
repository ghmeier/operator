package github

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/ghmeier/operator/plugins/pullrequests"
)

const mine = "author:@me"

func searchingProviderFor(repositories ...pullrequests.Repository) *provider {
	result := providerFor(repositories...)
	result.search = mine
	return result
}

func TestPullRequestsSearchEachRepositoryWhenASearchIsSet(t *testing.T) {
	stub := stubShell(t, `{"data": {
  "viewer": {"login": "viewer"},
  "repository0": {"nodes": [
    {"number": 1, "title": "Mine", "url": "https://example.test/storefront/1", "updatedAt": "2026-11-10T10:00:00Z",
     "author": {"login": "viewer", "__typename": "User"}, "reviewRequests": {"nodes": []}}
  ]},
  "repository1": {"nodes": []}
}}`)

	pullRequests, viewer, err := searchingProviderFor(storefront, partners).PullRequests()

	if err != nil {
		t.Fatal(err)
	}
	if viewer != "viewer" || len(pullRequests) != 1 || pullRequests[0].Number != 1 || pullRequests[0].Repository != storefront {
		t.Fatalf("pull requests = %v, viewer = %q", pullRequests, viewer)
	}
	query := stub.commands[0][4]
	for index, source := range []pullrequests.Repository{storefront, partners} {
		expected := fmt.Sprintf(`repository%d: search(query: "repo:%s is:pr is:open sort:updated-desc %s", type: ISSUE`, index, source.FullName(), mine)
		if !strings.Contains(query, expected) {
			t.Fatalf("query is missing %s:\n%s", expected, query)
		}
	}
	if strings.Contains(query, "fragment pullRequestFields") {
		t.Fatalf("query defines a fragment it does not use:\n%s", query)
	}
}

func TestDataOfOpenPullRequestsComesFromTheSearchWhenOneIsSet(t *testing.T) {
	searching := searchingProviderFor(storefront, partners)
	for _, example := range []struct {
		selection, node string
		load            func() (any, error)
		expected        any
	}{
		{
			lineCountsSelection, `"url": "first", "additions": 5, "deletions": 2`,
			func() (any, error) { return searching.LineCounts(partners) },
			map[string]pullrequests.LineCount{"first": {Additions: 5, Deletions: 2}},
		},
		{
			searching.ciStatesSelection(), `"url": "first", "commits": {"nodes": [{"commit": {"statusCheckRollup": {"state": "FAILURE"}}}]}`,
			func() (any, error) { return searching.CIStates(partners) },
			map[string]pullrequests.CIState{"first": pullrequests.CIStateFailing},
		},
		{
			timelineSelection, `"number": 7, "url": "first", "timelineItems": {"nodes": [{"__typename": "ReadyForReviewEvent", "id": "ready-1"}]}`,
			func() (any, error) {
				items, err := searching.Timeline(partners)
				return len(items), err
			},
			1,
		},
	} {
		stub := stubShell(t, `{"data": {"repository": {"nodes": [{`+example.node+`}]}}}`)

		loaded, err := example.load()

		if err != nil || !reflect.DeepEqual(loaded, example.expected) {
			t.Errorf("loaded = %v, err = %v, expected %v", loaded, err, example.expected)
		}
		stub.assertCommands(t, []string{
			"gh", "api", "graphql", "-f", "query=" + searchedPullRequestsQuery(example.selection),
			"-f", "search=repo:" + partners.FullName() + " is:pr is:open sort:updated-desc " + mine,
		})
	}
}
