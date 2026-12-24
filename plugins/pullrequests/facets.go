package pullrequests

import (
	"fmt"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
)

const (
	people = "people"
	bots   = "bots"

	noLabel = "no label"
)

func (board *pullRequestBoard) facets(selectedRepositories []string, showBots bool) []plugin.Facet {
	var repositoryOptions []plugin.FacetOption
	for _, source := range board.provider.Repositories() {
		repositoryOptions = append(repositoryOptions, plugin.FacetOption{Value: source.FullName(), Label: source.Name})
	}
	selectedAuthors := people
	if showBots {
		selectedAuthors = bots
	}
	return []plugin.Facet{
		{
			Title:           "Repositories",
			Options:         repositoryOptions,
			Selected:        selectedRepositories,
			GivenForThisRun: len(selectedRepositories) > 0,
			Value:           func(row plugin.Row) string { return row.(Row).PullRequest.Repository.FullName() },
		},
		{
			Title:   "Authors",
			Options: []plugin.FacetOption{{Value: people, Label: people}, {Value: bots, Label: bots}},
			Value: func(row plugin.Row) string {
				if row.(Row).PullRequest.IsBot {
					return bots
				}
				return people
			},
			Single:          true,
			Selected:        []string{selectedAuthors},
			CycleKey:        "b",
			GivenForThisRun: showBots,
		},
		{
			Title:           "Labels",
			OptionsFromRows: true,
			Values: func(row plugin.Row) []string {
				if labels := row.(Row).PullRequest.Labels; len(labels) > 0 {
					return labels
				}
				return []string{noLabel}
			},
		},
	}
}

func resolveRepositories(available []Repository, values []string) ([]string, error) {
	var names []string
	for _, value := range values {
		var matches []Repository
		for _, source := range available {
			if strings.EqualFold(value, source.FullName()) || strings.EqualFold(value, source.Name) {
				matches = append(matches, source)
			}
		}
		switch len(matches) {
		case 0:
			fullNames := make([]string, len(available))
			for index, source := range available {
				fullNames[index] = source.FullName()
			}
			return nil, fmt.Errorf("unknown repository %q; configured repositories: %s", value, strings.Join(fullNames, ", "))
		case 1:
			names = append(names, matches[0].FullName())
		default:
			return nil, fmt.Errorf("repository name %q matches more than one owner; write it as owner/name", value)
		}
	}
	return names, nil
}
