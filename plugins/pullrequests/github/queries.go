package github

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

// GitHub returns at most 100 pull requests per query, so the order decides which ones a large repository lists.
const recentOpenPullRequests = `pullRequests(states: OPEN, first: 100, orderBy: {field: UPDATED_AT, direction: DESC})`

const (
	openPullRequestCountMargin = 5
	smallestTimelinePage       = 10
	// 100 is GitHub's maximum page size.
	largestTimelinePage = 100
)

// GitHub charges for the items a page could hold, so a smaller page costs less.
func (github *provider) timelinePageSize(source pullrequests.Repository) int {
	github.mutex.Lock()
	defer github.mutex.Unlock()
	count, known := github.openPullRequestCounts[source]
	if !known {
		return largestTimelinePage
	}
	return min(max(count+openPullRequestCountMargin, smallestTimelinePage), largestTimelinePage)
}

func (github *provider) rememberOpenPullRequestCount(source pullrequests.Repository, count int) {
	github.mutex.Lock()
	defer github.mutex.Unlock()
	if github.openPullRequestCounts == nil {
		github.openPullRequestCounts = map[pullrequests.Repository]int{}
	}
	github.openPullRequestCounts[source] = count
}

const pullRequestFields = `
fragment pullRequestFields on Repository {
  ` + recentOpenPullRequests + ` {
    nodes { ...pullRequestNodeFields }
  }
}
`

const pullRequestNodeFields = `
fragment pullRequestNodeFields on PullRequest {
  number
  title
  url
  isDraft
  headRefOid
  headRefName
  baseRefName
  isCrossRepository
  mergeStateStatus
  autoMergeRequest { enabledAt }
  isInMergeQueue
  updatedAt
  reviewDecision
  labels(first: 20) { nodes { name } }
  author { login __typename }
  reviewRequests(first: 20) {
    nodes {
      requestedReviewer {
        __typename
        ... on User { login }
        ... on Team { slug }
      }
    }
  }
}
`

const pullRequestQuery = `
query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) { state ...pullRequestNodeFields }
  }
}
` + pullRequestNodeFields

const lineCountsSelection = `url additions deletions`

const lineCountsQuery = `
query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    ` + recentOpenPullRequests + ` { nodes { ` + lineCountsSelection + ` } }
  }
}
`

const ciStatesSelection = `url commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }`

const ciStatesQuery = `
query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    ` + recentOpenPullRequests + ` {
      nodes { ` + ciStatesSelection + ` }
    }
  }
}
`

// The result is named "repository" so that openPullRequests reads the answer to this and to the repository queries.
func searchedPullRequestsQuery(selection string) string {
	return `
query($search: String!) {
  repository: search(query: $search, type: ISSUE, first: 100) {
    nodes { ... on PullRequest { ` + selection + ` } }
  }
}
`
}

// A JSON string is also a GraphQL string, and encoding a string cannot fail.
func graphQLString(text string) string {
	encoded, _ := json.Marshal(text)
	return string(encoded)
}

func (github *provider) pullRequestSearch(source pullrequests.Repository) string {
	return fmt.Sprintf("repo:%s is:pr is:open sort:updated-desc %s", source.FullName(), github.search)
}

func (github *provider) openPullRequestsCommand(source pullrequests.Repository, repositoryQuery, selection string, variables ...string) []string {
	if github.search != "" {
		return []string{
			"gh", "api", "graphql", "-f", "query=" + searchedPullRequestsQuery(selection), "-f", "search=" + github.pullRequestSearch(source),
		}
	}
	command := []string{"gh", "api", "graphql", "-f", "query=" + repositoryQuery, "-f", "owner=" + source.Owner, "-f", "name=" + source.Name}
	return append(command, variables...)
}

type openPullRequests[Node any] struct {
	PullRequests struct{ Nodes []Node }
	Nodes        []Node
}

func (list openPullRequests[Node]) nodes() []Node {
	return slices.Concat(list.PullRequests.Nodes, list.Nodes)
}

type pullRequestNode struct {
	Number            int
	Title             string
	URL               string `json:"url"`
	IsDraft           bool
	HeadRefOid        string
	HeadRefName       string
	BaseRefName       string
	IsCrossRepository bool
	MergeStateStatus  string
	AutoMergeRequest  *struct{ EnabledAt string }
	IsInMergeQueue    bool
	UpdatedAt         time.Time
	ReviewDecision    string
	Author            *authorNode
	Labels            struct{ Nodes []struct{ Name string } }
	ReviewRequests    struct {
		Nodes []struct {
			RequestedReviewer *struct {
				Typename string `json:"__typename"`
				Login    string
				Slug     string
			}
		}
	}
}

type authorNode struct {
	Login    string
	Typename string `json:"__typename"`
}

// GitHub shows "ghost" for a deleted account, which arrives as a null author.
func (author *authorNode) login() string {
	if author == nil {
		return "ghost"
	}
	return author.Login
}

func (author *authorNode) isBot() bool {
	return author != nil && author.Typename == "Bot"
}

func reviewDecisionFrom(text string) pullrequests.ReviewDecision {
	switch text {
	case "APPROVED":
		return pullrequests.ReviewDecisionApproved
	case "CHANGES_REQUESTED":
		return pullrequests.ReviewDecisionChangesRequested
	}
	return pullrequests.ReviewDecisionNone
}

func mergeStateFrom(text string) pullrequests.MergeState {
	switch text {
	case "CLEAN", "HAS_HOOKS", "UNSTABLE":
		return pullrequests.MergeStateReady
	case "DIRTY":
		return pullrequests.MergeStateConflicting
	case "BEHIND":
		return pullrequests.MergeStateBehind
	case "BLOCKED":
		return pullrequests.MergeStateBlocked
	case "DRAFT":
		return pullrequests.MergeStateDraft
	}
	return pullrequests.MergeStateUnknown
}

// GitHub answers UNKNOWN until it has worked the state out, and asking is what starts that work, so the
// next load gets the answer. Until then the last known state is the better answer.
func (github *provider) knownMergeState(url string, reported pullrequests.MergeState) pullrequests.MergeState {
	if reported != pullrequests.MergeStateUnknown {
		return reported
	}
	github.mutex.Lock()
	defer github.mutex.Unlock()
	return github.mergeStates[url]
}

func (github *provider) rememberMergeState(url string, state pullrequests.MergeState) {
	github.mutex.Lock()
	defer github.mutex.Unlock()
	if github.mergeStates == nil {
		github.mergeStates = map[string]pullrequests.MergeState{}
	}
	github.mergeStates[url] = state
}

func ciStateFrom(text string) pullrequests.CIState {
	switch text {
	case "SUCCESS":
		return pullrequests.CIStatePassing
	case "FAILURE", "ERROR":
		return pullrequests.CIStateFailing
	case "PENDING", "EXPECTED":
		return pullrequests.CIStateRunning
	}
	return pullrequests.CIStateNone
}

func (node pullRequestNode) pullRequest(source pullrequests.Repository) pullrequests.PullRequest {
	result := pullrequests.PullRequest{
		Repository:              source,
		Number:                  node.Number,
		Title:                   node.Title,
		URL:                     node.URL,
		Author:                  node.Author.login(),
		IsBot:                   node.Author.isBot(),
		IsDraft:                 node.IsDraft,
		HeadCommit:              node.HeadRefOid,
		HeadBranch:              node.HeadRefName,
		BaseBranch:              node.BaseRefName,
		HeadInAnotherRepository: node.IsCrossRepository,
		MergeState:              mergeStateFrom(node.MergeStateStatus),
		AutoMerge:               node.AutoMergeRequest != nil,
		InMergeQueue:            node.IsInMergeQueue,
		ReviewDecision:          reviewDecisionFrom(node.ReviewDecision),
		UpdatedAt:               node.UpdatedAt,
	}
	for _, request := range node.ReviewRequests.Nodes {
		reviewer := request.RequestedReviewer
		if reviewer == nil {
			continue
		}
		if reviewer.Typename == "Team" {
			result.RequestedTeams = append(result.RequestedTeams, reviewer.Slug)
		} else if reviewer.Login != "" {
			result.RequestedUsers = append(result.RequestedUsers, reviewer.Login)
		}
	}
	for _, label := range node.Labels.Nodes {
		result.Labels = append(result.Labels, label.Name)
	}
	return result
}

func (github *provider) PullRequests() (pullRequests []pullrequests.PullRequest, viewer string, err error) {
	var selections strings.Builder
	fragments := pullRequestNodeFields
	if github.search == "" {
		// GitHub rejects a query that defines a fragment it does not use.
		fragments = pullRequestFields + fragments
	}
	for index, source := range github.repositories {
		if github.search == "" {
			fmt.Fprintf(&selections, "repository%d: repository(owner: %q, name: %q) { ...pullRequestFields }\n", index, source.Owner, source.Name)
		} else {
			fmt.Fprintf(&selections, "repository%d: search(query: %s, type: ISSUE, first: 100) { nodes { ...pullRequestNodeFields } }\n", index, graphQLString(github.pullRequestSearch(source)))
		}
	}
	query := "query { viewer { login }\n" + selections.String() + "}\n" + fragments

	output, err := shell.Run("gh", "api", "graphql", "-f", "query="+query)
	if err != nil {
		return nil, "", err
	}
	var response struct {
		Data map[string]json.RawMessage
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, "", err
	}
	var viewerNode struct{ Login string }
	if err := json.Unmarshal(response.Data["viewer"], &viewerNode); err != nil {
		return nil, "", err
	}
	mergeStates := map[string]pullrequests.MergeState{}
	for index, source := range github.repositories {
		var repositoryNode openPullRequests[pullRequestNode]
		if err := json.Unmarshal(response.Data[fmt.Sprintf("repository%d", index)], &repositoryNode); err != nil {
			return nil, "", err
		}
		nodes := repositoryNode.nodes()
		github.rememberOpenPullRequestCount(source, len(nodes))
		for _, node := range nodes {
			pullRequest := node.pullRequest(source)
			pullRequest.MergeState = github.knownMergeState(pullRequest.URL, pullRequest.MergeState)
			mergeStates[pullRequest.URL] = pullRequest.MergeState
			pullRequests = append(pullRequests, pullRequest)
		}
	}
	github.mutex.Lock()
	github.mergeStates = mergeStates
	github.mutex.Unlock()
	sort.SliceStable(pullRequests, func(i, j int) bool {
		return pullRequests[i].UpdatedAt.After(pullRequests[j].UpdatedAt)
	})
	return pullRequests, viewerNode.Login, nil
}

func (github *provider) PullRequest(pr pullrequests.PullRequest) (pullrequests.PullRequest, bool, error) {
	output, err := shell.Run(
		"gh", "api", "graphql", "-f", "query="+pullRequestQuery,
		"-f", "owner="+pr.Repository.Owner, "-f", "name="+pr.Repository.Name, "-F", fmt.Sprintf("number=%d", pr.Number),
	)
	if err != nil {
		return pullrequests.PullRequest{}, false, err
	}
	var response struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					State string
					pullRequestNode
				}
			}
		}
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return pullrequests.PullRequest{}, false, err
	}
	found := response.Data.Repository.PullRequest
	current := found.pullRequest(pr.Repository)
	current.MergeState = github.knownMergeState(current.URL, current.MergeState)
	github.rememberMergeState(current.URL, current.MergeState)
	current.Merged = found.State == "MERGED"
	return current, found.State == "OPEN", nil
}

// GitHub computes line counts and CI states slowly, so they are fetched apart from the board.
func (github *provider) LineCounts(source pullrequests.Repository) (map[string]pullrequests.LineCount, error) {
	output, err := shell.Run(github.openPullRequestsCommand(source, lineCountsQuery, lineCountsSelection)...)
	if err != nil {
		return nil, err
	}
	var response struct {
		Data struct {
			Repository openPullRequests[struct {
				URL       string `json:"url"`
				Additions int
				Deletions int
			}]
		}
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, err
	}
	counts := map[string]pullrequests.LineCount{}
	for _, node := range response.Data.Repository.nodes() {
		counts[node.URL] = pullrequests.LineCount{Additions: node.Additions, Deletions: node.Deletions}
	}
	return counts, nil
}

func (github *provider) CIStates(source pullrequests.Repository) (map[string]pullrequests.CIState, error) {
	output, err := shell.Run(github.openPullRequestsCommand(source, ciStatesQuery, ciStatesSelection)...)
	if err != nil {
		return nil, err
	}
	var response struct {
		Data struct {
			Repository openPullRequests[struct {
				URL     string `json:"url"`
				Commits struct {
					Nodes []struct {
						Commit struct {
							StatusCheckRollup *struct{ State string }
						}
					}
				}
			}]
		}
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, err
	}
	states := map[string]pullrequests.CIState{}
	for _, node := range response.Data.Repository.nodes() {
		states[node.URL] = pullrequests.CIStateNone
		if len(node.Commits.Nodes) > 0 && node.Commits.Nodes[0].Commit.StatusCheckRollup != nil {
			states[node.URL] = ciStateFrom(node.Commits.Nodes[0].Commit.StatusCheckRollup.State)
		}
	}
	return states, nil
}
