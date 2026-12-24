package agentplans

import (
	"flag"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/pullrequests"
	"github.com/ghmeier/operator/plugins/requests"
)

const pluginName = "agent_plans"

const BoardName = pluginName

func init() {
	plugin.Register(&agentPlansPlugin{})
}

type agentPlansPlugin struct{}

func (*agentPlansPlugin) Name() string { return pluginName }

func (*agentPlansPlugin) Description() plugin.Description {
	return plugin.Description{
		Adds:              "plans, research notes, and handoffs from your local checkouts",
		Needs:             "directories in repositories at the top of the file that have documents, or [agent_plans] repositories, and a program that keeps the documents, which opr --setup offers to install once this is on",
		ReadsRepositories: true,
	}
}

func (*agentPlansPlugin) Flags(*flag.FlagSet) {}

func (*agentPlansPlugin) Setup(host *plugin.Host) error {
	settings, err := loadSettings(host.Section, host.ResolvePath, host.Repositories(), host.Checkouts())
	if err != nil {
		return err
	}
	provider, err := newProvider(settings.providerName)
	if err != nil {
		return err
	}
	settings.logins = newLoginResolver(provider)
	settings.pullRequests = newPullRequestLookup(provider)
	settings.editor = host.Editor()
	settings.images = host.Images()
	host.AddChecksOf(settings.documents)
	if len(settings.sharedPaths) > 0 {
		host.AddCheck(settings.sharedCheckoutsCheck())
	}
	host.AddBoard(board(settings))
	host.AddAction(BoardName, changesAction(host.OpenerFor))
	host.AddTool(readDocumentTool())
	if host.Enabled(pullrequests.BoardName) {
		host.AddColumn(pullrequests.BoardName, settings.pullRequestColumn())
		host.AddAction(pullrequests.BoardName, settings.openLinkedPlanAction())
	}
	if host.Enabled(requests.BoardName) {
		linked := newDocumentRequests()
		host.AddColumn(requests.BoardName, settings.requestColumn(linked))
		host.AddAction(requests.BoardName, settings.openLinkedPlanAction())
		host.AddColumn(BoardName, linked.column())
		host.AddAction(BoardName, linked.openAction(host.OpenerFor))
	}
	return nil
}
