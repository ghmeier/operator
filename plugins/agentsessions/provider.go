package agentsessions

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/registry"
	"github.com/ghmeier/operator/internal/ui"
)

type Provider interface {
	Sessions() ([]Session, error)
	Send(session Session, message string) error
	StartCommand(name, prompt string) []string
}

type chatProvider interface {
	Watch(ctx context.Context, session Session, update func(ChatUpdate)) error
}

type toolServerReacher interface{ ReachesToolServer() bool }

type configurationValidator interface {
	Validate() error
}

type ProviderSettings struct {
	Command       []string
	ToolServerURL string
}

type ProviderFactory func(settings ProviderSettings) (Provider, error)

var providers = registry.New[ProviderFactory](pluginName, "provider", "agent session provider")

func RegisterProvider(name string, factory ProviderFactory) {
	providers.Register(name, factory)
}

type MessageQueuer interface {
	QueuesMessages() bool
}

type availabilityReporter interface {
	Available() bool
}

type namedProvider struct {
	name              string
	provider          Provider
	chat              chatProvider
	queuesMessages    bool
	reachesToolServer bool
	available         func() bool
}

func newNamedProvider(name string, provider Provider) namedProvider {
	member := namedProvider{name: name, provider: provider, reachesToolServer: true, available: func() bool { return true }}
	member.chat, _ = provider.(chatProvider)
	if queuer, queues := provider.(MessageQueuer); queues {
		member.queuesMessages = queuer.QueuesMessages()
	}
	if reacher, says := provider.(toolServerReacher); says {
		member.reachesToolServer = reacher.ReachesToolServer()
	}
	if reporter, reports := provider.(availabilityReporter); reports {
		member.available = reporter.Available
	}
	return member
}

func newProvider(name string, settings ProviderSettings) (Provider, error) {
	factory, err := providers.Lookup(name)
	if err != nil {
		return nil, err
	}
	return factory(settings)
}

func newNamedProviders(configured configuredProviders, settings ProviderSettings) ([]namedProvider, error) {
	names := configured.names
	if len(names) == 0 {
		return defaultProviders(settings)
	}
	registered := providers.Names()
	built := make([]namedProvider, len(names))
	for index, name := range names {
		if !slices.Contains(registered, name) {
			return nil, fmt.Errorf("[%s] %s names %q, which is not supported; supported providers: %s", pluginName, configured.key, name, strings.Join(registered, ", "))
		}
		provider, err := newProvider(name, settings)
		if err != nil {
			return nil, err
		}
		if validator, validates := provider.(configurationValidator); validates {
			if err := validator.Validate(); err != nil {
				return nil, err
			}
		}
		built[index] = newNamedProvider(name, provider)
	}
	return built, nil
}

func defaultProviders(settings ProviderSettings) ([]namedProvider, error) {
	var available []namedProvider
	for _, name := range providers.Names() {
		provider, err := newProvider(name, settings)
		if err != nil {
			return nil, err
		}
		if member := newNamedProvider(name, provider); member.available() {
			available = append(available, member)
		}
	}
	if len(available) > 0 {
		// Keep existing launch preferences when a new harness is also installed.
		priority := func(member namedProvider) int {
			if p, ok := member.provider.(interface{ DefaultOrder() int }); ok {
				return p.DefaultOrder()
			}
			return 0
		}
		slices.SortStableFunc(available, func(a, b namedProvider) int { return cmp.Compare(priority(a), priority(b)) })
		return available, nil
	}
	provider, err := newProvider(defaultProviderName, settings)
	if err != nil {
		return nil, err
	}
	return []namedProvider{newNamedProvider(defaultProviderName, provider)}, nil
}

type combinedProvider struct {
	members []namedProvider
	replies *replyWatcher
	now     func() time.Time
	memory  *sessionMemory
	listed  *listedRepositories

	exchange   Exchange
	answerLine func(sessionName string) string

	publish func(events ...plugin.Event)
	actor   string
}

func (combined combinedProvider) sendingAs(actor string) combinedProvider {
	combined.actor = actor
	return combined
}

func (combined combinedProvider) Sessions() ([]Session, error) {
	answer, err := combined.answeredSessions()
	return answer.sessions, err
}

type sessionsAnswer struct {
	sessions      []Session
	silentSources []string
	failures      error
}

func (combined combinedProvider) answeredSessions() (sessionsAnswer, error) {
	results := make([][]Session, len(combined.members))
	failures := make([]error, len(combined.members))
	var waiting sync.WaitGroup
	for index, member := range combined.members {
		waiting.Go(func() {
			results[index], failures[index] = member.provider.Sessions()
		})
	}
	waiting.Wait()
	listedAt := combined.currentTime()
	var sessions, unrelayed []Session
	var silentSources []string
	var errs []error
	for index, member := range combined.members {
		if failures[index] != nil {
			errs = append(errs, failures[index])
			silentSources = append(silentSources, member.name)
			continue
		}
		var listed []Session
		for _, session := range results[index] {
			session.Provider = member.name
			if repository, found := combined.listed.repositoryAt(session.Directory); found {
				session.Repository = repository
			}
			listed = append(listed, session)
			if !combined.asksForAnswers(member) {
				unrelayed = append(unrelayed, session)
			}
		}
		combined.memory.remember(member.name, listed, listedAt)
		sessions = append(sessions, listed...)
	}
	if len(errs) == len(combined.members) {
		return sessionsAnswer{}, joinFailures(errs...)
	}
	if combined.exchange != nil {
		joined, err := combined.exchange.Sessions()
		if err != nil {
			errs = append(errs, err)
			silentSources = append(silentSources, exchangeName)
		} else {
			onlyInExchange := sessionsOnlyInExchange(joined, sessions)
			combined.memory.remember(exchangeName, onlyInExchange, listedAt)
			sessions = append(sessions, onlyInExchange...)
		}
	}
	combined.clearPassedLimits(sessions)
	if combined.replies != nil {
		combined.replies.publishNewReplies(unrelayed)
	}
	return sessionsAnswer{sessions: sessions, silentSources: silentSources, failures: joinFailures(errs...)}, nil
}

func (combined combinedProvider) matchableSessions() ([]Session, error) {
	answer, err := combined.answeredSessions()
	if err != nil {
		return nil, err
	}
	var local, joined []Session
	for _, session := range answer.sessions {
		if session.Provider == exchangeName {
			joined = append(joined, session)
		} else {
			local = append(local, session)
		}
	}
	for _, source := range answer.silentSources {
		remembered := combined.memory.recall(source, combined.currentTime())
		if source == exchangeName {
			joined = remembered
		} else {
			local = append(local, remembered...)
		}
	}
	sessions := append(local, sessionsOnlyInExchange(joined, local)...)
	combined.clearPassedLimits(sessions)
	return sessions, nil
}

type sourceFailures []error

func (failures sourceFailures) Error() string {
	var messages []string
	for _, failure := range failures {
		if message := ui.FirstLine(failure); !slices.Contains(messages, message) {
			messages = append(messages, message)
		}
	}
	return strings.Join(messages, "; ")
}

func (failures sourceFailures) Unwrap() []error { return failures }

func joinFailures(failures ...error) error {
	switch len(failures) {
	case 0:
		return nil
	case 1:
		return failures[0]
	}
	return sourceFailures(failures)
}

func (combined combinedProvider) currentTime() time.Time {
	if combined.now == nil {
		return time.Now()
	}
	return combined.now()
}

func (combined combinedProvider) clearPassedLimits(sessions []Session) {
	now := combined.currentTime()
	for index, session := range sessions {
		if session.Limited && !session.LimitedUntil.IsZero() && !now.Before(session.LimitedUntil) {
			sessions[index].Limited = false
			sessions[index].LimitedUntil = time.Time{}
		}
	}
}

func (combined combinedProvider) memberOf(session Session) (namedProvider, bool) {
	for _, member := range combined.members {
		if member.name == session.Provider || (session.Provider == "" && len(combined.members) == 1) {
			return member, true
		}
	}
	return namedProvider{}, false
}

func (combined combinedProvider) chatMemberOf(session Session) (chatProvider, bool) {
	member, _ := combined.memberOf(session)
	return member.chat, member.chat != nil
}

func (combined combinedProvider) asksForAnswers(member namedProvider) bool {
	return combined.answerLine != nil && member.reachesToolServer
}

func (combined combinedProvider) hasJoinedExchange(session Session) bool {
	if combined.exchange == nil {
		return false
	}
	joined, err := combined.exchange.Sessions()
	return err == nil && slices.ContainsFunc(joined, withID(session.ID))
}

func sessionsOnlyInExchange(joined, listed []Session) []Session {
	others := slices.DeleteFunc(slices.Clone(joined), func(session Session) bool { return slices.ContainsFunc(listed, withID(session.ID)) })
	for index := range others {
		others[index].Provider = exchangeName
	}
	return others
}

func withID(id string) func(Session) bool {
	return func(session Session) bool { return session.ID == id }
}

func (combined combinedProvider) Send(session Session, message string) error {
	if err := combined.deliver(session, message); err != nil {
		return err
	}
	combined.recordMessage(session, message, message)
	return nil
}

func (combined combinedProvider) Answer(session Session, question Question, answer string) error {
	if err := combined.exchange.Answer(question, answer); err != nil {
		return err
	}
	detail := question.Text + "\n\n"
	if question.Detail != "" {
		detail += question.Detail + "\n\n"
	}
	combined.recordMessage(session, answer, detail+answer)
	return nil
}

func (combined combinedProvider) recordMessage(session Session, message, detail string) {
	combined.publish(plugin.Event{
		Board: pluginName, RowKey: session.rowKey(), Kind: EventSessionMessage, Actor: combined.actor,
		Summary: "to " + session.Name + ": " + ui.FirstLineOfText(message), Detail: detail,
	})
}

func (combined combinedProvider) deliver(session Session, message string) error {
	if isMailbox(session.ID) && combined.exchange == nil {
		return fmt.Errorf("%s cannot be reached, because the program that delivers messages between sessions is not installed", session.ID)
	}
	if isMailbox(session.ID) || combined.hasJoinedExchange(session) {
		return combined.exchange.Send(session.ID, message)
	}
	if member, found := combined.memberOf(session); found {
		if combined.asksForAnswers(member) {
			message = strings.TrimRight(message, "\n") + "\n\n" + combined.answerLine(session.Name)
		}
		return member.provider.Send(session, message)
	}
	return fmt.Errorf("session %s belongs to the provider %q, which is not in [%s] providers", session.Name, session.Provider, pluginName)
}

func (combined combinedProvider) Watch(ctx context.Context, session Session, update func(ChatUpdate)) error {
	if chat, chats := combined.chatMemberOf(session); chats {
		return chat.Watch(ctx, session, update)
	}
	return fmt.Errorf("session %s belongs to the provider %q, which cannot follow a conversation", session.Name, session.Provider)
}

func (combined combinedProvider) StartCommand(name, prompt string) []string {
	return combined.members[0].provider.StartCommand(name, prompt)
}

func (combined combinedProvider) handoffProvider(limited Session) (string, bool) {
	for _, member := range combined.members {
		if member.name == limited.Provider {
			continue
		}
		if member.available() && canStartSessions(member.provider) {
			return member.name, true
		}
	}
	return "", false
}

func canStartSessions(provider Provider) bool {
	return len(provider.StartCommand("probe", "probe")) > 0
}

func queuesMessages(provider combinedProvider, session Session) bool {
	member, _ := provider.memberOf(session)
	return member.queuesMessages
}

func canChat(provider combinedProvider, session Session) bool {
	_, chats := provider.chatMemberOf(session)
	return chats
}
