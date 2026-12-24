package github

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentplans"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

func stubGraphQL(t *testing.T, answer func(arguments []string) string) *[][]string {
	t.Helper()
	var calls [][]string
	originalRun, originalRunIn := shell.Run, shell.RunIn
	t.Cleanup(func() { shell.Run, shell.RunIn = originalRun, originalRunIn })
	shell.RunIn = func(string, ...string) ([]byte, error) { return []byte("git@github.com:acme/storefront.git\n"), nil }
	shell.Run = func(arguments ...string) ([]byte, error) {
		calls = append(calls, arguments)
		return []byte(answer(arguments)), nil
	}
	return &calls
}

func TestPullRequestsAsksOneAliasedQueryForTheCommitsOfTheLinks(t *testing.T) {
	calls := stubGraphQL(t, func([]string) string { return `{"data":{"repository":{"link0":null,"link1":null}}}` })
	links := []agentplans.Link{{Branch: "feature/sign-in", Commit: "aaa"}, {Branch: "feature/validation", Commit: "bbb"}}

	_, err := provider{}.PullRequests("/docs", "", links)

	if err != nil {
		t.Fatal(err)
	}
	query := `query($owner: String!, $name: String!, $commit0: GitObjectID!, $commit1: GitObjectID!) {
  repository(owner: $owner, name: $name) {
    link0: object(oid: $commit0) { ...associatedPullRequests }
    link1: object(oid: $commit1) { ...associatedPullRequests }
  }
}

fragment associatedPullRequests on Commit {
  associatedPullRequests(first: 10) {
    nodes {
      number
      title
      url
      isDraft
      merged
      state
      headRefOid
      headRefName
      baseRefName
      author { login }
    }
  }
}
`
	expected := [][]string{{"gh", "api", "graphql", "-f", "query=" + query, "-f", "owner=acme", "-f", "name=storefront", "-f", "commit0=aaa", "-f", "commit1=bbb"}}
	if !reflect.DeepEqual(*calls, expected) {
		t.Fatalf("gh commands = %q, expected %q", *calls, expected)
	}
}

func TestPullRequestsKeepsThePullRequestsOfTheLinksBranchThatMergedOrAreOpen(t *testing.T) {
	stubGraphQL(t, func([]string) string {
		return `{"data":{"repository":{
  "link0":{"associatedPullRequests":{"nodes":[
    {"number":74,"title":"Rename the tool","url":"https://github.com/acme/storefront/pull/74","isDraft":false,"merged":true,"state":"MERGED","headRefOid":"abc","headRefName":"feature/sign-in","baseRefName":"main","author":{"login":"ada-l"}},
    {"number":75,"title":"Stacked on top","url":"https://github.com/acme/storefront/pull/75","merged":false,"state":"OPEN","headRefName":"feature/stacked","baseRefName":"feature/sign-in","author":{"login":"ada-l"}}
  ]}},
  "link1":{"associatedPullRequests":{"nodes":[
    {"number":80,"title":"Validate","url":"https://github.com/acme/storefront/pull/80","isDraft":true,"merged":false,"state":"OPEN","headRefOid":"def","headRefName":"feature/validation","baseRefName":"main","author":null},
    {"number":81,"title":"Abandoned try","url":"https://github.com/acme/storefront/pull/81","merged":false,"state":"CLOSED","headRefName":"feature/validation","baseRefName":"main","author":{"login":"ada-l"}}
  ]}},
  "link2":null
}}}`
	})
	signIn, validation, unpushed := agentplans.Link{Branch: "feature/sign-in", Commit: "aaa"}, agentplans.Link{Branch: "feature/validation", Commit: "bbb"}, agentplans.Link{Branch: "feature/draft", Commit: "ccc"}
	storefront := pullrequests.Repository{Owner: "acme", Name: "storefront"}

	found, err := provider{}.PullRequests("/docs", "", []agentplans.Link{signIn, validation, unpushed, {Branch: "feature/empty"}})

	expected := map[agentplans.Link][]pullrequests.PullRequest{
		signIn: {{
			Repository: storefront, Number: 74, Title: "Rename the tool", URL: "https://github.com/acme/storefront/pull/74", Author: "ada-l",
			Merged: true, HeadCommit: "abc", HeadBranch: "feature/sign-in", BaseBranch: "main",
		}},
		validation: {{
			Repository: storefront, Number: 80, Title: "Validate", URL: "https://github.com/acme/storefront/pull/80",
			IsDraft: true, HeadCommit: "def", HeadBranch: "feature/validation", BaseBranch: "main",
		}},
		unpushed: nil,
	}
	if err != nil || !reflect.DeepEqual(found, expected) {
		t.Fatalf("found = %+v, error = %v, expected %+v", found, err, expected)
	}
}

func TestPullRequestsAsksOnceMoreForEachFiftyLinks(t *testing.T) {
	calls := stubGraphQL(t, func([]string) string { return `{"data":{"repository":{}}}` })
	links := make([]agentplans.Link, linksPerQuery+1)
	for index := range links {
		links[index] = agentplans.Link{Branch: "feature", Commit: fmt.Sprintf("commit%d", index)}
	}

	found, err := provider{}.PullRequests("/docs", "", links)

	if err != nil || len(found) != len(links) {
		t.Fatalf("found %d links, error = %v, expected %d", len(found), err, len(links))
	}
	if len(*calls) != 2 || !strings.Contains((*calls)[1][len((*calls)[1])-1], links[linksPerQuery].Commit) {
		t.Fatalf("gh commands = %q, expected two with the last link in the second", *calls)
	}
}
