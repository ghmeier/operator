package shortcut

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/requests"
)

const (
	providerName   = "shortcut"
	defaultSearch  = "!is:done !is:archived"
	installProgram = "npm install -g @shortcut-cli/shortcut-cli"
)

func init() {
	requests.RegisterProvider(providerName, func(decodeSection requests.SectionDecoder, _ []string) (requests.Provider, error) {
		return newProvider(decodeSection)
	})
}

type provider struct {
	sources []requests.Source
}

func newProvider(decodeSection requests.SectionDecoder) (*provider, error) {
	var section struct {
		Sources []requests.Source `toml:"sources"`
	}
	if err := decodeSection(providerName, &section); err != nil {
		return nil, err
	}
	for index := range section.Sources {
		section.Sources[index].Search = cmp.Or(section.Sources[index].Search, defaultSearch)
	}
	if err := requests.CheckSources(providerName, section.Sources); err != nil {
		return nil, err
	}
	return &provider{sources: section.Sources}, nil
}

type storySearch struct {
	Data []story `json:"data"`
}

type story struct {
	ID              int      `json:"id"`
	AppURL          string   `json:"app_url"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	StoryType       string   `json:"story_type"`
	WorkflowStateID int      `json:"workflow_state_id"`
	OwnerIDs        []string `json:"owner_ids"`
	Labels          []struct {
		Name string `json:"name"`
	} `json:"labels"`
	UpdatedAt  time.Time `json:"updated_at"`
	BranchName string    `json:"formatted_vcs_branch_name"`
}

type workflow struct {
	States []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"states"`
}

type member struct {
	ID      string `json:"id"`
	Profile struct {
		Name        string `json:"name"`
		MentionName string `json:"mention_name"`
	} `json:"profile"`
}

func api(path string, arguments ...string) ([]byte, error) {
	output, err := shell.Run(append([]string{"short", "api", path}, arguments...)...)
	if errors.Is(err, exec.ErrNotFound) {
		return nil, fmt.Errorf("short is not installed; install it with: %s, then run: short install (%w)", installProgram, err)
	}
	return output, err
}

func searchStories(search string) ([]story, error) {
	output, err := api("/search/stories", "-f", "page_size=250", "-f", "query="+search)
	if err != nil {
		return nil, err
	}
	var found storySearch
	if err := json.Unmarshal(output, &found); err != nil {
		return nil, fmt.Errorf("short api /search/stories printed what cannot be read: %w", err)
	}
	// An answer without the list is not an empty search, which would report every story as closed.
	if found.Data == nil {
		return nil, errors.New("short api /search/stories printed no list of stories")
	}
	return found.Data, nil
}

func stateNames() (map[int]string, error) {
	output, err := api("/workflows")
	if err != nil {
		return nil, err
	}
	var workflows []workflow
	if err := json.Unmarshal(output, &workflows); err != nil {
		return nil, fmt.Errorf("short api /workflows printed what cannot be read: %w", err)
	}
	names := map[int]string{}
	for _, listed := range workflows {
		for _, state := range listed.States {
			names[state.ID] = state.Name
		}
	}
	return names, nil
}

func memberNames() (map[string]string, error) {
	output, err := api("/members")
	if err != nil {
		return nil, err
	}
	var members []member
	if err := json.Unmarshal(output, &members); err != nil {
		return nil, fmt.Errorf("short api /members printed what cannot be read: %w", err)
	}
	names := map[string]string{}
	for _, listed := range members {
		names[listed.ID] = cmp.Or(listed.Profile.Name, listed.Profile.MentionName)
	}
	return names, nil
}

func (provider *provider) Listings() []requests.Listing {
	stories := make([][]story, len(provider.sources))
	failures := make([]error, len(provider.sources))
	var states map[int]string
	var statesErr error
	var members map[string]string
	var membersErr error
	var group sync.WaitGroup
	group.Go(func() { states, statesErr = stateNames() })
	group.Go(func() { members, membersErr = memberNames() })
	for index, source := range provider.sources {
		group.Go(func() { stories[index], failures[index] = searchStories(source.Search) })
	}
	group.Wait()

	listings := make([]requests.Listing, len(provider.sources))
	for index, source := range provider.sources {
		if err := cmp.Or(failures[index], statesErr, membersErr); err != nil {
			listings[index].Err = fmt.Errorf("%s: %w", source.Repository, err)
			continue
		}
		for _, found := range stories[index] {
			listings[index].Requests = append(listings[index].Requests, requestOf(found, source.Repository, states, members))
		}
	}
	return listings
}

func requestOf(found story, repository string, states map[int]string, members map[string]string) requests.Request {
	var owners []string
	for _, id := range found.OwnerIDs {
		if name := members[id]; name != "" {
			owners = append(owners, name)
		}
	}
	var labels []string
	for _, label := range found.Labels {
		labels = append(labels, label.Name)
	}
	id := fmt.Sprintf("sc-%d", found.ID)
	return requests.Request{
		ID:         id,
		URL:        found.AppURL,
		Key:        id,
		Repository: repository,
		Branch:     found.BranchName,
		Title:      found.Name,
		Body:       found.Description,
		Type:       found.StoryType,
		Status:     states[found.WorkflowStateID],
		Owners:     owners,
		Labels:     labels,
		Updated:    found.UpdatedAt,
	}
}
