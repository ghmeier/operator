package requests

import (
	"flag"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

const pluginName = "requests"

const BoardName = pluginName

const RequestKind = "request"

func init() {
	plugin.Register(&requestsPlugin{})
}

type requestsPlugin struct{}

func (*requestsPlugin) Name() string { return pluginName }

func (*requestsPlugin) Description() plugin.Description {
	return plugin.Description{
		Adds:              "bugs, features, and projects from your trackers, to start plans for",
		Needs:             "repositories at the top of the file, or the provider's sources, such as [[github_issues.sources]]",
		ReadsRepositories: true,
	}
}

func (*requestsPlugin) ProviderTables() []string { return providers.Names() }

func (*requestsPlugin) Flags(*flag.FlagSet) {}

func (*requestsPlugin) Setup(host *plugin.Host) error {
	settings, err := loadSettings(host.Section, host.ResolvePath)
	if err != nil {
		return err
	}
	board := &requestsBoard{cloneRoot: settings.cloneRoot, checkouts: host.Checkouts()}
	for _, name := range settings.providerNames {
		factory, err := providers.Lookup(name)
		if err != nil {
			return err
		}
		provider, err := factory(host.Section, host.Repositories())
		if err != nil {
			return err
		}
		host.AddChecksOf(provider)
		board.providers = append(board.providers, &configuredProvider{name: name, provider: provider, lastListed: map[int][]Request{}})
	}
	host.AddBoard(board.spec(settings.display))
	host.AddOpener(RequestKind, openRequest)
	if host.Enabled(pullrequests.BoardName) {
		host.AddColumn(BoardName, pullRequestsColumn(host.Rows))
	}
	for _, tool := range tools() {
		host.AddTool(tool)
	}
	return nil
}
