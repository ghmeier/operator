package githubissues

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/requests"
)

const (
	providerName = "github_issues"
	listingLimit = "200"
)

func init() {
	requests.RegisterProvider(providerName, func(decodeSection requests.SectionDecoder, repositories []string) (requests.Provider, error) {
		return newProvider(decodeSection, repositories)
	})
}

type provider struct {
	sources                []requests.Source
	fromSharedRepositories bool
}

func (provider *provider) settingName() string {
	if provider.fromSharedRepositories {
		return "repositories"
	}
	return "[" + providerName + "] sources"
}

func newProvider(decodeSection requests.SectionDecoder, sharedRepositories []string) (*provider, error) {
	var section struct {
		Sources []requests.Source `toml:"sources"`
	}
	if err := decodeSection(providerName, &section); err != nil {
		return nil, err
	}
	if section.Sources == nil {
		return providerOfRepositories(sharedRepositories)
	}
	if len(section.Sources) == 0 {
		return nil, fmt.Errorf("[%s] sources must list at least one source, or be left out to use the top-level repositories", providerName)
	}
	if err := requests.CheckSources(providerName, section.Sources); err != nil {
		return nil, err
	}
	return &provider{sources: section.Sources}, nil
}

func providerOfRepositories(repositories []string) (*provider, error) {
	if len(repositories) == 0 {
		return nil, plugin.NoRepositories(fmt.Errorf("[%s] has no repositories to list; set repositories at the top of the file, or add at least one [[%s.sources]] with a repository", providerName, providerName))
	}
	sources := make([]requests.Source, len(repositories))
	for index, repository := range repositories {
		sources[index] = requests.Source{Repository: repository}
	}
	return &provider{sources: sources, fromSharedRepositories: true}, nil
}

func (provider *provider) issuesTurnedOff(err error) bool {
	// gh reports this only in the text of its message.
	return err != nil && provider.fromSharedRepositories && strings.Contains(err.Error(), "has disabled issues")
}

type issue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	URL    string `json:"url"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Assignees []struct {
		Login string `json:"login"`
	} `json:"assignees"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (provider *provider) Listings() []requests.Listing {
	listings := make([]requests.Listing, len(provider.sources))
	var group sync.WaitGroup
	for index, source := range provider.sources {
		group.Go(func() {
			listed, err := openIssues(source)
			if provider.issuesTurnedOff(err) {
				listed, err = nil, nil
			}
			if err != nil {
				err = fmt.Errorf("%s: %w", source.Repository, err)
			}
			listings[index] = requests.Listing{Requests: listed, Err: err}
		})
	}
	group.Wait()
	return listings
}

func openIssues(source requests.Source) ([]requests.Request, error) {
	repository := source.Repository
	arguments := []string{"gh", "issue", "list", "-R", repository, "--state", "open", "--limit", listingLimit, "--json", "number,title,body,url,assignees,labels,updatedAt"}
	if source.Search != "" {
		arguments = append(arguments, "--search", source.Search)
	}
	output, err := shell.Run(arguments...)
	if err != nil {
		return nil, err
	}
	var issues []issue
	if err := json.Unmarshal(output, &issues); err != nil {
		return nil, fmt.Errorf("gh issue list printed what cannot be read: %w", err)
	}
	listed := make([]requests.Request, len(issues))
	for index, found := range issues {
		var owners []string
		for _, assignee := range found.Assignees {
			owners = append(owners, assignee.Login)
		}
		var labels []string
		for _, label := range found.Labels {
			labels = append(labels, label.Name)
		}
		listed[index] = requests.Request{
			ID:            fmt.Sprintf("%s#%d", repository, found.Number),
			URL:           found.URL,
			Key:           fmt.Sprintf("issue-%d", found.Number),
			KeyRepository: repository,
			ShortID:       fmt.Sprintf("#%d", found.Number),
			Repository:    repository,
			Title:         found.Title,
			Body:          found.Body,
			Status:        "open",
			Owners:        owners,
			Labels:        labels,
			Updated:       found.UpdatedAt,
		}
	}
	return listed, nil
}
