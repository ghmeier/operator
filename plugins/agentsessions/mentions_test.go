package agentsessions

import (
	"slices"
	"testing"
)

func TestMentionsListTheLatestMentionFirstWithoutRepeats(t *testing.T) {
	var mentions Mentions

	mentions.Add("see https://github.com/acme/shop/pull/1 and .apl/plan/a.md")
	mentions.Add("then https://github.com/acme/shop/pull/2 and .apl/plan/devices/b.md")
	mentions.Add("again https://github.com/acme/shop/pull/1 and .apl/plan/a.md")

	expectedPullRequests := []PullRequestReference{{Repository: "acme/shop", Number: 1}, {Repository: "acme/shop", Number: 2}}
	if got := mentions.PullRequests(); !slices.Equal(got, expectedPullRequests) {
		t.Fatalf("pull requests = %v, expected %v", got, expectedPullRequests)
	}
	if got := mentions.Documents(); !slices.Equal(got, []DocumentReference{{File: "plan/a.md"}, {File: "plan/devices/b.md"}}) {
		t.Fatalf("documents = %v", got)
	}
}
