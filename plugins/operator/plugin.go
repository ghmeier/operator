package operator

import (
	"context"
	"flag"
	"fmt"
	"os"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/agentplans"
	"github.com/ghmeier/operator/plugins/agentsessions"
	"github.com/ghmeier/operator/plugins/events"
	"github.com/ghmeier/operator/plugins/pullrequests"
	"github.com/ghmeier/operator/plugins/requests"
)

const pluginName = "operator"

func init() {
	plugin.Register(&operatorPlugin{})
}

type operatorPlugin struct{}

func (*operatorPlugin) Name() string { return pluginName }

func (*operatorPlugin) Description() plugin.Description {
	return plugin.Description{
		Adds:           "an agent that acts on board events, such as failing checks",
		Needs:          "[mcp] address and claude",
		UsesToolServer: true,
	}
}

var adviceSources plugin.AdviceSources

func RegisterAdvice(advice func() []plugin.Finding) {
	adviceSources.Register(advice)
}

func (*operatorPlugin) Advice() []plugin.Finding { return adviceSources.Advice() }

func (*operatorPlugin) Flags(*flag.FlagSet) {}

func (*operatorPlugin) Setup(host *plugin.Host) error {
	loaded, err := loadSettings(host.Section, host.ResolvePath)
	if err != nil {
		return err
	}
	if host.ToolServerURL() == "" {
		return fmt.Errorf("[%s] needs [mcp] address, because the operator agent reads the board through opr's tools", pluginName)
	}
	startFresh := host.Enabled(events.BoardName)
	candidates, err := buildProviders(host, loaded, startFresh)
	if err != nil {
		return err
	}
	for _, candidate := range candidates {
		host.AddChecksOf(candidate.provider)
	}
	var provider Provider = candidates[0].provider
	var fallback *fallbackProvider
	if len(candidates) > 1 {
		fallback = newFallbackProvider(candidates, host.Publish)
		fallback.startsFresh = startFresh
		provider = fallback
	}
	loop := newTurnLoop(provider, loaded.maxTurnsPerHour, loaded.ignoredEvents, host.Publish)
	if fallback != nil {
		fallback.recentReplies = loop.recentReplies
	}
	host.OnShutdown(loop.shutdown)
	loop.inScope = func(event plugin.Event) bool { return inScope(host, loaded.tiers, event) }
	todoPath, err := host.StatePath(todoStateKind)
	if err != nil {
		return fmt.Errorf("[%s] to-dos have nowhere to be saved: %w", pluginName, err)
	}
	todos, err := openTodoBook(todoPath, time.Now)
	if err != nil {
		return err
	}
	loop.openTodos = todos.all
	loop.recaller.readRows = func(ctx context.Context, boardName string) ([]plugin.ToolRow, bool, error) {
		if !host.Enabled(boardName) {
			return nil, false, nil
		}
		return host.ReadRows(ctx, boardName)
	}
	if startFresh {
		loop.recaller.history = host.EventHistory
	}
	host.AddTool(addTodoTool(todos, loaded.tiers, host.Publish))
	host.AddTool(resolveTodoTool(todos, host.Publish))
	board := &operatorBoard{loop: loop, todos: todos, readOnly: host.ToolIsReadOnly, publish: host.Publish}
	host.AddBoard(board.chatSpec())
	todosSpec := board.todosSpec()
	todosSpec.Display = loaded.display
	host.AddBoard(todosSpec)
	if host.Enabled(pullrequests.BoardName) {
		board.pullRequestPrefill = func(url string) string {
			row, found := host.Row(pullrequests.BoardName, url)
			if !found {
				return ""
			}
			return row.(pullrequests.Row).PullRequest.MessagePrefill()
		}
		host.AddColumn(pullrequests.BoardName, todoColumn(todos))
		host.AddAction(pullrequests.BoardName, todoAction(todos))
		host.AddAction(pullrequests.BoardName, messageAction(loop, func(row plugin.Row) string {
			return row.(pullrequests.Row).PullRequest.MessagePrefill()
		}))
		host.AddAction(pullrequests.BoardName, commentAction(loop))
	}
	if host.Enabled(agentplans.BoardName) {
		host.AddAction(agentplans.BoardName, messageAction(loop, func(row plugin.Row) string {
			return row.(agentplans.Row).MessagePrefill()
		}))
	}
	if host.Enabled(agentsessions.BoardName) {
		host.AddAction(agentsessions.BoardName, messageAction(loop, func(row plugin.Row) string {
			return row.(agentsessions.Row).MessagePrefill()
		}))
	}
	if host.Enabled(requests.BoardName) {
		host.AddAction(requests.BoardName, messageAction(loop, func(row plugin.Row) string {
			return row.(requests.Row).MessagePrefill()
		}))
	}
	host.Subscribe(func(events []plugin.Event) tea.Cmd {
		var commands []tea.Cmd
		if loop.receive(events) {
			commands = append(commands, wakeChat)
		}
		if changesBoard(events) {
			commands = append(commands, host.RefreshBoard(BoardName))
		}
		return tea.Batch(commands...)
	})
	return nil
}

func inScope(host *plugin.Host, tiers []string, event plugin.Event) bool {
	if event.Board != pullrequests.BoardName {
		return true
	}
	if row, hasRow := event.Row.(pullrequests.Row); hasRow {
		return inTiers(row, tiers)
	}
	row, found := host.Row(pullrequests.BoardName, event.RowKey)
	if !found {
		return false
	}
	return inTiers(row.(pullrequests.Row), tiers)
}

func inTiers(row pullrequests.Row, tiers []string) bool {
	return slices.ContainsFunc(tiers, row.InTier)
}

func buildProviders(host *plugin.Host, loaded settings, startFresh bool) ([]namedProvider, error) {
	var candidates []namedProvider
	for index, name := range loaded.providerNames {
		statePath, err := host.StatePath(providerStateKind + "-" + name)
		if err != nil {
			return nil, fmt.Errorf("[%s] the agent's conversation has nowhere to be saved: %w", pluginName, err)
		}
		if index == 0 {
			if err := takeOverEarlierConversation(host, statePath); err != nil {
				return nil, err
			}
		}
		provider, err := newProvider(name, ProviderSettings{
			Model: loaded.model, Effort: loaded.effort, ToolServerURL: host.ToolServerURL(),
			Instructions: func() (string, error) { return instructionsFor(loaded, startFresh) },
			StatePath:    statePath,
			StartFresh:   startFresh,
		})
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, namedProvider{name: name, provider: provider})
	}
	return candidates, nil
}

func takeOverEarlierConversation(host *plugin.Host, statePath string) error {
	earlierPath, err := host.StatePath(providerStateKind)
	if err != nil {
		return fmt.Errorf("[%s] the agent's conversation has nowhere to be saved: %w", pluginName, err)
	}
	if _, err := os.Stat(statePath); err == nil || !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(earlierPath, statePath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("[%s] the agent's earlier conversation could not be moved to %s: %w", pluginName, statePath, err)
	}
	return nil
}
