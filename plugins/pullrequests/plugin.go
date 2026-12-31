package pullrequests

import (
	"flag"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/images"
	"github.com/ghmeier/operator/internal/plugin"
)

const pluginName = "pull_requests"

const BoardName = pluginName

func init() {
	plugin.Register(&pullRequestsPlugin{})
}

type pullRequestsPlugin struct {
	repositories []string
	showBots     bool
	now          func() time.Time
}

func (*pullRequestsPlugin) Name() string { return pluginName }

func (*pullRequestsPlugin) Description() plugin.Description {
	return plugin.Description{
		Adds:              "open pull requests, with diffs, comments, and actions",
		Needs:             "repositories at the top of the file, or the provider's own, such as [github] repositories",
		ReadsRepositories: true,
	}
}

func (*pullRequestsPlugin) ProviderTables() []string { return providers.Names() }

func (pullRequests *pullRequestsPlugin) Flags(flags *flag.FlagSet) {
	flags.Func("repo", "start with only this repository selected, as a name or owner/name (repeatable)", func(value string) error {
		pullRequests.repositories = append(pullRequests.repositories, value)
		return nil
	})
	flags.BoolVar(&pullRequests.showBots, "bots", false, "start on bot-authored pull requests")
}

type pullRequestBoard struct {
	provider   Provider
	settings   boardSettings
	checkouts  plugin.Checkouts
	notCloned  []string
	editor     config.Editor
	reviewTeam string
	diffs      *diffCache
	members    *rememberedListCache
	labels     *rememberedListCache
	reviews    *pendingReviews
	host       *plugin.Host
	images     *images.Gallery
}

func (pullRequests *pullRequestsPlugin) Setup(host *plugin.Host) error {
	settings, err := loadSettings(host.Section, host.ResolvePath)
	if err != nil {
		return err
	}
	provider, err := NewProvider(settings.ProviderName, host.Section, host.Repositories())
	if err != nil {
		return err
	}
	selected, err := resolveRepositories(provider.Repositories(), pullRequests.repositories)
	if err != nil {
		return plugin.UsageError(err)
	}
	board := &pullRequestBoard{
		provider:   provider,
		settings:   settings,
		checkouts:  host.Checkouts(),
		notCloned:  notCloned(provider, settings, host),
		editor:     host.Editor(),
		reviewTeam: provider.ReviewTeam(),
		diffs:      newDiffCache(),
		members:    newRememberedListCache(pullRequests.now),
		labels:     newRememberedListCache(pullRequests.now),
		reviews:    newPendingReviews(),
		host:       host,
		images:     host.Images(),
	}
	for _, tool := range board.tools() {
		host.AddTool(tool)
	}
	host.AddChecksOf(provider)
	host.AddChecksOf(board)
	host.AddBoard(plugin.Board{
		Name:    BoardName,
		Title:   "Pull requests",
		RowNoun: "open pull requests",
		Load:    board.load,
		Reload:  board.reload,
		Restore: board.restoreRows,
		Section: board.section(),
		Changes: pullRequestChanges,
		Columns: board.columns(),
		Actions: board.actions(),
		Facets:  board.facets(selected, pullRequests.showBots),
		Display: settings.Display,
	})
	host.AddOpener(ChangeSetKind, board.openChangeSet)
	host.AddFeed(plugin.Feed{Name: BoardName, Poll: board.pollTimeline})
	host.Subscribe(reportHowPullRequestsLeft(host, provider))
	return nil
}

type ownRepositoryList interface{ ListsItsOwnRepositories() bool }

func notCloned(provider Provider, settings boardSettings, host *plugin.Host) []string {
	if own, says := provider.(ownRepositoryList); settings.CloneRootSet || says && own.ListsItsOwnRepositories() {
		return nil
	}
	checkouts := host.Checkouts()
	return slices.DeleteFunc(host.Repositories(), func(repository string) bool { return checkouts.Listed(repository) != "" })
}

func (board *pullRequestBoard) pollTimelineSoon() tea.Cmd {
	return board.host.PollFeed(BoardName)
}

func (board *pullRequestBoard) reload(row plugin.Row) (plugin.Row, error) {
	previous := row.(Row)
	pr, open, err := board.provider.PullRequest(previous.PullRequest)
	if err != nil {
		return nil, err
	}
	if !open {
		board.diffs.forget(previous.PullRequest)
		return nil, nil
	}
	return board.newRow(pr, previous.Viewer, previous.TeamMembers, previous.RepositoryLabels), nil
}

func (board *pullRequestBoard) newRow(pr PullRequest, viewer string, teamMembers, repositoryLabels []string) Row {
	row := Row{
		PullRequest:      pr,
		Viewer:           viewer,
		TeamMembers:      teamMembers,
		RepositoryLabels: repositoryLabels,
		Checkout:         board.checkoutOf(pr.Repository),
	}
	row.AgentsMayChange = board.settings.agentsMayChange(row)
	row.tier = board.settings.tierName(row)
	return row
}

func (board *pullRequestBoard) checkoutOf(repository Repository) string {
	return board.checkouts.Directory(repository.FullName(), board.settings.CloneRoot)
}

func (board *pullRequestBoard) restoreRows(saved []byte) ([]plugin.Row, error) {
	restored, err := plugin.RestoreRows[Row](saved)
	if err != nil {
		return nil, err
	}
	rows := make([]plugin.Row, len(restored))
	for index, row := range restored {
		previous := row.(Row)
		rows[index] = board.newRow(previous.PullRequest, previous.Viewer, previous.TeamMembers, previous.RepositoryLabels)
	}
	return rows, nil
}

func (board *pullRequestBoard) load() ([]plugin.Row, error) {
	waitForMembers := board.loadTeamMembers()
	waitForLabels := board.loadRepositoryLabels()
	pullRequests, viewer, err := board.provider.PullRequests()
	membersByOwner := waitForMembers()
	labelsByRepository := waitForLabels()
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(pullRequests, func(first, second PullRequest) int { return second.UpdatedAt.Compare(first.UpdatedAt) })
	board.diffs.retainOnly(pullRequests)
	rows := make([]plugin.Row, len(pullRequests))
	for index, pr := range pullRequests {
		rows[index] = board.newRow(pr, viewer, membersByOwner[strings.ToLower(pr.Repository.Owner)], labelsByRepository[pr.Repository.FullName()])
	}
	return inStackOrder(rows), nil
}

func (board *pullRequestBoard) section() func(plugin.Row) int {
	if len(board.settings.Order) == 0 {
		return nil
	}
	return board.settings.section
}

func (board *pullRequestBoard) loadTeamMembers() func() map[string][]string {
	var repositories []Repository
	if board.reviewTeam != "" {
		repositories = board.provider.Repositories()
	}
	return loadRememberedLists(board.members, repositories,
		func(repository Repository) string { return strings.ToLower(repository.Owner) },
		board.provider.TeamMembers)
}

func (board *pullRequestBoard) loadRepositoryLabels() func() map[string][]string {
	return loadRememberedLists(board.labels, board.provider.Repositories(), Repository.FullName, board.provider.RepositoryLabels)
}

func loadRememberedLists(cache *rememberedListCache, repositories []Repository, keyOf func(Repository) string, list func(Repository) ([]string, error)) func() map[string][]string {
	var keys []string
	var listed []Repository
	for _, repository := range repositories {
		key := keyOf(repository)
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
			listed = append(listed, repository)
		}
	}
	results := make([][]string, len(keys))
	var group sync.WaitGroup
	for index, repository := range listed {
		group.Go(func() {
			key := keys[index]
			values, fresh := cache.lookup(key)
			if !fresh {
				if current, err := list(repository); err == nil {
					values = current
					cache.remember(key, values)
				}
			}
			results[index] = values
		})
	}
	return func() map[string][]string {
		group.Wait()
		byKey := make(map[string][]string, len(keys))
		for index, key := range keys {
			byKey[key] = results[index]
		}
		return byKey
	}
}
