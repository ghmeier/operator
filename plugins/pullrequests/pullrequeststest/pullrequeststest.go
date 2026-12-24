package pullrequeststest

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/ghmeier/operator/plugins/pullrequests"
)

type Provider struct {
	pullrequests.Provider

	Source      pullrequests.Repository
	Open        []pullrequests.PullRequest
	Diffs       map[string]string
	DiffFailure map[string]error

	mutex  sync.Mutex
	posted []PostedComment
}

type PostedComment struct {
	PullRequest pullrequests.PullRequest
	Target      pullrequests.CommentTarget
	Body        string
}

func (provider *Provider) Diff(pullRequest pullrequests.PullRequest) (string, string, error) {
	return provider.Diffs[pullRequest.URL], pullRequest.HeadCommit, provider.DiffFailure[pullRequest.URL]
}

func (provider *Provider) Comments(pullrequests.PullRequest) ([]pullrequests.ReviewComment, error) {
	return nil, nil
}

func (provider *Provider) PostComment(pullRequest pullrequests.PullRequest, target pullrequests.CommentTarget, body string) error {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	provider.posted = append(provider.posted, PostedComment{PullRequest: pullRequest, Target: target, Body: body})
	return nil
}

func (provider *Provider) PostedComments() []PostedComment {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	return slices.Clone(provider.posted)
}

func (provider *Provider) Repositories() []pullrequests.Repository {
	return []pullrequests.Repository{provider.Source}
}

func (provider *Provider) ReviewTeam() string { return "" }

func (provider *Provider) TeamMembers(pullrequests.Repository) ([]string, error) { return nil, nil }

func (provider *Provider) RepositoryLabels(pullrequests.Repository) ([]string, error) {
	return nil, nil
}

func (provider *Provider) ChangeLabels(pullrequests.PullRequest, []string, []string) error {
	return nil
}

func (provider *Provider) PullRequests() ([]pullrequests.PullRequest, string, error) {
	return provider.Open, "viewer", nil
}

func (provider *Provider) PullRequest(pullRequest pullrequests.PullRequest) (pullrequests.PullRequest, bool, error) {
	for _, open := range provider.Open {
		if open.URL == pullRequest.URL {
			return open, true, nil
		}
	}
	return pullRequest, false, nil
}

func (provider *Provider) LineCounts(pullrequests.Repository) (map[string]pullrequests.LineCount, error) {
	return nil, nil
}

func (provider *Provider) CIStates(pullrequests.Repository) (map[string]pullrequests.CIState, error) {
	return nil, nil
}

func (provider *Provider) Timeline(pullrequests.Repository) ([]pullrequests.TimelineItem, error) {
	return nil, nil
}

func (provider *Provider) Image(address string) ([]byte, error) {
	return nil, fmt.Errorf("no image at %s", address)
}

func Register(t testing.TB, provider pullrequests.Provider) string {
	t.Helper()
	name := fmt.Sprintf("fake-%p", provider)
	pullrequests.RegisterProvider(name, func(pullrequests.SectionDecoder, []string) (pullrequests.Provider, error) {
		return provider, nil
	})
	return name
}
