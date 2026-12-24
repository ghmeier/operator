package pullrequests

import "github.com/ghmeier/operator/internal/registry"

type Provider interface {
	Repositories() []Repository
	ReviewTeam() string
	PullRequests() (pullRequests []PullRequest, viewer string, err error)
	PullRequest(pullRequest PullRequest) (PullRequest, bool, error)
	LineCounts(repository Repository) (map[string]LineCount, error)
	CIStates(repository Repository) (map[string]CIState, error)
	Timeline(repository Repository) ([]TimelineItem, error)
	Diff(pullRequest PullRequest) (text string, headCommit string, err error)
	ChangedFiles(pullRequest PullRequest) ([]string, error)
	Description(pullRequest PullRequest) (Description, error)
	SaveDescription(pullRequest PullRequest, description Description) error
	Comments(pullRequest PullRequest) ([]ReviewComment, error)
	Conversation(pullRequest PullRequest) ([]ConversationEntry, error)
	PostComment(pullRequest PullRequest, target CommentTarget, body string) error
	SetDraft(pullRequest PullRequest, draft bool) error
	SetAutoMerge(pullRequest PullRequest, enabled bool) error
	Merge(pullRequest PullRequest) error
	Close(pullRequest PullRequest) error
	RequestReview(pullRequest PullRequest, reviewer Reviewer) error
	TeamMembers(repository Repository) ([]string, error)
	RepositoryLabels(repository Repository) ([]string, error)
	ChangeLabels(pullRequest PullRequest, add, remove []string) error
	SubmitReview(pullRequest PullRequest, review Review) error
	Image(address string) ([]byte, error)
}

type SectionDecoder func(name string, target any) error

type ProviderFactory func(decodeSection SectionDecoder, repositories []string) (Provider, error)

var providers = registry.New[ProviderFactory](pluginName, "provider", "pull request provider")

func RegisterProvider(name string, factory ProviderFactory) {
	providers.Register(name, factory)
}

func NewProvider(name string, decodeSection SectionDecoder, repositories []string) (Provider, error) {
	factory, err := providers.Lookup(name)
	if err != nil {
		return nil, err
	}
	return factory(decodeSection, repositories)
}
