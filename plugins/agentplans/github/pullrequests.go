package github

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentplans"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

const linksPerQuery = 50

const associatedPullRequestsFragment = `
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

type associatedPullRequestNode struct {
	Number      int
	Title       string
	URL         string `json:"url"`
	IsDraft     bool
	Merged      bool
	State       string
	HeadRefOid  string
	HeadRefName string
	BaseRefName string
	Author      *struct{ Login string }
}

func (node associatedPullRequestNode) pullRequest(repository pullrequests.Repository) pullrequests.PullRequest {
	pullRequest := pullrequests.PullRequest{
		Repository: repository, Number: node.Number, Title: node.Title, URL: node.URL, IsDraft: node.IsDraft,
		Merged: node.Merged, HeadCommit: node.HeadRefOid, HeadBranch: node.HeadRefName, BaseBranch: node.BaseRefName,
	}
	if node.Author != nil {
		pullRequest.Author = node.Author.Login
	}
	return pullRequest
}

func (provider) PullRequests(directory, known string, links []agentplans.Link) (map[agentplans.Link][]pullrequests.PullRequest, error) {
	var asked []agentplans.Link
	seen := map[agentplans.Link]bool{}
	for _, link := range links {
		if link.Commit != "" && !seen[link] {
			seen[link] = true
			asked = append(asked, link)
		}
	}
	found := map[agentplans.Link][]pullrequests.PullRequest{}
	if len(asked) == 0 {
		return found, nil
	}
	repository, err := repositoryOf(directory, known)
	if err != nil {
		return nil, err
	}
	owner, name, _ := strings.Cut(repository, "/")
	source := pullrequests.Repository{Owner: owner, Name: name}
	for start := 0; start < len(asked); start += linksPerQuery {
		batch := asked[start:min(start+linksPerQuery, len(asked))]
		if err := lookUpLinks(source, batch, found); err != nil {
			return nil, err
		}
	}
	return found, nil
}

func lookUpLinks(source pullrequests.Repository, links []agentplans.Link, found map[agentplans.Link][]pullrequests.PullRequest) error {
	var declarations, selections strings.Builder
	arguments := []string{"gh", "api", "graphql", "-f", "", "-f", "owner=" + source.Owner, "-f", "name=" + source.Name}
	for index, link := range links {
		fmt.Fprintf(&declarations, ", $commit%d: GitObjectID!", index)
		fmt.Fprintf(&selections, "    link%d: object(oid: $commit%d) { ...associatedPullRequests }\n", index, index)
		arguments = append(arguments, "-f", fmt.Sprintf("commit%d=%s", index, link.Commit))
	}
	arguments[4] = "query=query($owner: String!, $name: String!" + declarations.String() + ") {\n" +
		"  repository(owner: $owner, name: $name) {\n" + selections.String() + "  }\n}\n" + associatedPullRequestsFragment

	output, err := shell.Run(arguments...)
	if err != nil {
		return err
	}
	var response struct {
		Data struct {
			Repository map[string]*struct {
				AssociatedPullRequests struct{ Nodes []associatedPullRequestNode }
			}
		}
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return fmt.Errorf("cannot read the pull requests of the linked commits: %w", err)
	}
	for index, link := range links {
		// GitHub answers null for a commit it does not have, such as one never pushed.
		commit := response.Data.Repository[fmt.Sprintf("link%d", index)]
		found[link] = nil
		if commit == nil {
			continue
		}
		for _, node := range commit.AssociatedPullRequests.Nodes {
			if node.HeadRefName == link.Branch && (node.Merged || node.State != "CLOSED") {
				found[link] = append(found[link], node.pullRequest(source))
			}
		}
	}
	return nil
}
