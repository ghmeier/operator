package github

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

func init() {
	pullrequests.RegisterProvider("github", newProvider)
}

var repositoryPartPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

const (
	ownRepositoriesSetting    = "[github] repositories"
	sharedRepositoriesSetting = "repositories"
)

type provider struct {
	repositories        []pullrequests.Repository
	repositoriesSetting string
	reviewTeam          string
	search              string
	ignoredStatuses     []string

	mutex                 sync.Mutex
	openPullRequestCounts map[pullrequests.Repository]int
	mergeStates           map[string]pullrequests.MergeState
}

func parseRepository(text string) (pullrequests.Repository, bool) {
	owner, name, found := strings.Cut(text, "/")
	if !found || !repositoryPartPattern.MatchString(owner) || !repositoryPartPattern.MatchString(name) {
		return pullrequests.Repository{}, false
	}
	return pullrequests.Repository{Owner: owner, Name: name}, true
}

func newProvider(decodeSection pullrequests.SectionDecoder, sharedRepositories []string) (pullrequests.Provider, error) {
	var section struct {
		Repositories    []string `toml:"repositories"`
		ReviewTeam      string   `toml:"review_team"`
		Search          string   `toml:"search"`
		IgnoredStatuses []string `toml:"ignored_statuses"`
	}
	if err := decodeSection("github", &section); err != nil {
		return nil, err
	}
	setting, entries := ownRepositoriesSetting, section.Repositories
	if entries == nil {
		setting, entries = sharedRepositoriesSetting, sharedRepositories
	} else if len(entries) == 0 {
		return nil, errors.New("[github] repositories must list at least one repository, or be left out to use the top-level repositories")
	}
	if len(entries) == 0 {
		return nil, plugin.NoRepositories(errors.New(`[github] has no repositories to list; set repositories at the top of the file, or [github] repositories`))
	}
	result := &provider{repositoriesSetting: setting, reviewTeam: section.ReviewTeam, search: strings.TrimSpace(section.Search), ignoredStatuses: slices.Compact(slices.Sorted(slices.Values(section.IgnoredStatuses)))}
	for _, text := range entries {
		parsed, valid := parseRepository(text)
		if !valid {
			return nil, fmt.Errorf(`[github] repositories entry %q must be written as "owner/name"`, text)
		}
		if slices.Contains(result.repositories, parsed) {
			return nil, fmt.Errorf("[github] repositories lists %q more than once", text)
		}
		result.repositories = append(result.repositories, parsed)
	}
	return result, nil
}

func (github *provider) Repositories() []pullrequests.Repository {
	return github.repositories
}

func (github *provider) ListsItsOwnRepositories() bool {
	return github.repositoriesSetting == ownRepositoriesSetting
}

func (github *provider) ReviewTeam() string {
	return github.reviewTeam
}

func apiEndpoint(pr pullrequests.PullRequest) string {
	return fmt.Sprintf("repos/%s/pulls/%d", pr.Repository.FullName(), pr.Number)
}
