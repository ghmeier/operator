package agentsessions

import (
	"flag"
	"fmt"
	"slices"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/agentplans"
	"github.com/ghmeier/operator/plugins/pullrequests"
	"github.com/ghmeier/operator/plugins/requests"
)

const pluginName = "agent_sessions"

func init() {
	plugin.Register(&agentSessionsPlugin{now: time.Now})
}

type agentSessionsPlugin struct {
	now func() time.Time
}

func (*agentSessionsPlugin) Name() string { return pluginName }

func (*agentSessionsPlugin) Description() plugin.Description {
	return plugin.Description{
		Adds:  "your live agent sessions, marks on their work, and messages to them",
		Needs: "the session provider's program on the PATH",
	}
}

var adviceSources plugin.AdviceSources

func RegisterAdvice(advice func() []plugin.Finding) {
	adviceSources.Register(advice)
}

func (*agentSessionsPlugin) Advice() []plugin.Finding { return adviceSources.Advice() }

func windowCommandCheck(windowCommand []string) plugin.Check {
	return plugin.Check{Title: "[agent_sessions] window_command", Run: func() []plugin.Finding {
		return []plugin.Finding{plugin.ExecutableFinding("[agent_sessions] window_command", windowCommand[0])}
	}}
}

func (*agentSessionsPlugin) Flags(*flag.FlagSet) {}

func (sessions *agentSessionsPlugin) Setup(host *plugin.Host) error {
	settings, err := loadSettings(host.Section, host.ResolvePath)
	if err != nil {
		return err
	}
	members, err := newNamedProviders(settings.providers, ProviderSettings{Command: settings.command, RelayModel: settings.relayModel, ToolServerURL: host.ToolServerURL()})
	if err != nil {
		return err
	}
	provider := combinedProvider{members: members, replies: newReplyWatcher(host.Publish, sessions.now()), now: sessions.now, memory: &sessionMemory{}, exchange: availableExchange(), listed: newListedRepositories(host.Repositories(), host.Checkouts())}
	switch {
	case provider.exchange != nil:
		provider.answerLine = func(sessionName string) string { return exchangeAnswerLine(provider.exchange, sessionName) }
		host.AddFeed(answerFeed(provider.exchange, provider))
	case host.ToolServerURL() != "":
		provider.answerLine = answerLine
		host.AddTool(replyTool(host))
	}
	for index, member := range members {
		host.AddChecksOf(member.provider)
		if provider.asksForAnswers(member.provider) {
			members[index].provider = replyLineProvider{Provider: member.provider, line: provider.answerLine}
		}
	}
	if settings.chat && !slices.ContainsFunc(members, func(member namedProvider) bool { _, chats := member.provider.(chatProvider); return chats }) {
		return fmt.Errorf("[%s] none of the providers can follow a conversation; leave out chat", pluginName)
	}
	host.AddChecksOf(registeredExchange)
	starter := newSessionStarter(provider, settings.windowCommand, sessions.now)
	for _, tool := range tools(provider) {
		host.AddTool(tool)
	}
	host.AddBoard(sessionsBoard(provider, settings.display))
	host.AddAction(BoardName, messageAction(provider, sessionTopic, settings.chat))
	host.AddAction(BoardName, handoffAction(provider, starter, sessionHandoff))
	host.AddAction(BoardName, openAction("s"))
	if host.Enabled(pullrequests.BoardName) || host.Enabled(agentplans.BoardName) || host.Enabled(requests.BoardName) {
		if len(settings.windowCommand) > 0 {
			host.AddCheck(windowCommandCheck(settings.windowCommand))
		}
		host.AddTool(starter.tool())
	}
	if host.Enabled(pullrequests.BoardName) {
		host.AddColumn(pullrequests.BoardName, pullRequestColumn(provider, settings.mark))
		host.AddAction(pullrequests.BoardName, messageAction(provider, pullRequestTopic, settings.chat))
		host.AddAction(pullrequests.BoardName, handoffAction(provider, starter, pullRequestHandoff))
		host.AddAction(pullrequests.BoardName, commentAction(provider))
		host.AddAction(pullrequests.BoardName, openAction("s"))
	}
	if host.Enabled(agentplans.BoardName) {
		host.AddColumn(agentplans.BoardName, planColumn(provider, settings.mark))
		host.AddAction(agentplans.BoardName, messageAction(provider, documentTopic, settings.chat))
		host.AddAction(agentplans.BoardName, handoffAction(provider, starter, documentHandoff))
		host.AddAction(agentplans.BoardName, commentAction(provider))
		host.AddAction(agentplans.BoardName, openAction("o"))
	}
	if host.Enabled(requests.BoardName) {
		host.AddColumn(requests.BoardName, requestColumn(provider, settings.mark))
		host.AddAction(requests.BoardName, messageAction(provider, requestTopic, settings.chat))
		host.AddAction(requests.BoardName, openAction("s"))
		host.AddAction(requests.BoardName, startRequestAction(starter))
	}
	return nil
}
