package github

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

type commitNodes struct {
	Nodes []struct{ Commit commitNode }
}

type commitNode struct {
	StatusCheckRollup *struct {
		State    string
		Contexts struct {
			CheckRunCountsByState      []stateCount
			StatusContextCountsByState []stateCount
		}
	}
	Status map[string]*struct{ State string }
}

type stateCount struct {
	State string
	Count int
}

func (commits commitNodes) latest() commitNode {
	if len(commits.Nodes) == 0 {
		return commitNode{}
	}
	return commits.Nodes[0].Commit
}

func (github *provider) ciStatesSelection() string {
	if len(github.ignoredStatuses) == 0 {
		return "url commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }"
	}
	var ignored strings.Builder
	for index, name := range github.ignoredStatuses {
		fmt.Fprintf(&ignored, " ignored%d: context(name: %s) { state }", index, graphQLString(name))
	}
	return "url commits(last: 1) { nodes { commit { statusCheckRollup { state contexts { checkRunCountsByState { state count } statusContextCountsByState { state count } } } status {" + ignored.String() + " } } } }"
}

func (github *provider) CIStates(source pullrequests.Repository) (map[string]pullrequests.CIState, error) {
	selection := github.ciStatesSelection()
	output, err := shell.Run(github.openPullRequestsCommand(source, ciStatesQuery(selection), selection)...)
	if err != nil {
		return nil, err
	}
	var response struct {
		Data struct {
			Repository openPullRequests[struct {
				URL     string `json:"url"`
				Commits commitNodes
			}]
		}
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, err
	}
	states := map[string]pullrequests.CIState{}
	for _, node := range response.Data.Repository.nodes() {
		states[node.URL] = node.Commits.latest().ciState()
	}
	return states, nil
}

func (commit commitNode) ciState() pullrequests.CIState {
	if commit.StatusCheckRollup == nil {
		return pullrequests.CIStateNone
	}
	var ignoredStates []string
	for _, status := range commit.Status {
		if status != nil {
			ignoredStates = append(ignoredStates, status.State)
		}
	}
	if len(ignoredStates) == 0 {
		return ciStateFrom(commit.StatusCheckRollup.State)
	}
	return commit.ciStateWithout(ignoredStates)
}

func (commit commitNode) ciStateWithout(ignoredStates []string) pullrequests.CIState {
	contexts := commit.StatusCheckRollup.Contexts
	statuses := slices.Clone(contexts.StatusContextCountsByState)
	for index := range statuses {
		for _, state := range ignoredStates {
			if statuses[index].State == state {
				statuses[index].Count--
			}
		}
	}
	combined := pullrequests.CIStateNone
	for _, counted := range slices.Concat(contexts.CheckRunCountsByState, statuses) {
		if counted.Count < 1 {
			continue
		}
		switch counted.State {
		case "FAILURE", "ERROR", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE":
			return pullrequests.CIStateFailing
		case "SUCCESS", "NEUTRAL", "SKIPPED":
			if combined == pullrequests.CIStateNone {
				combined = pullrequests.CIStatePassing
			}
		default:
			combined = pullrequests.CIStateRunning
		}
	}
	return combined
}
