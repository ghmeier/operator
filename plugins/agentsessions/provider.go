package agentsessions

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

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

func reachesToolServer(provider Provider) bool {
	reacher, says := provider.(toolServerReacher)
	return !says || reacher.ReachesToolServer()
}

type configurationValidator interface {
	Validate() error
}

type ProviderSettings struct {
	Command       []string
	RelayModel    string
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
	name     string
	provider Provider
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
		built[index] = namedProvider{name: name, provider: provider}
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
		if reporter, reports := provider.(availabilityReporter); !reports || reporter.Available() {
			available = append(available, namedProvider{name: name, provider: provider})
		}
	}
	if len(available) > 0 {
		return available, nil
	}
	provider, err := newProvider(defaultProviderName, settings)
	if err != nil {
		return nil, err
	}
	return []namedProvider{{name: defaultProviderName, provider: provider}}, nil
}

type combinedProvider struct {
	members []namedProvider
	replies *replyWatcher
	now     func() time.Time
	memory  *sessionMemory
	listed  *listedRepositories

	exchange   Exchange
	answerLine func(sessionName string) string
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
		waiting.Add(1)
		go func() {
			defer waiting.Done()
			results[index], failures[index] = member.provider.Sessions()
		}()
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
			if !combined.asksForAnswers(member.provider) {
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
	messages := make([]string, len(failures))
	for index, failure := range failures {
		messages[index] = ui.FirstLine(failure)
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

func (combined combinedProvider) memberOf(session Session) (Provider, bool) {
	for _, member := range combined.members {
		if member.name == session.Provider || (session.Provider == "" && len(combined.members) == 1) {
			return member.provider, true
		}
	}
	return nil, false
}

func (combined combinedProvider) chatMemberOf(session Session) (chatProvider, bool) {
	member, found := combined.memberOf(session)
	if !found {
		return nil, false
	}
	chat, chats := member.(chatProvider)
	return chat, chats
}

func (combined combinedProvider) asksForAnswers(provider Provider) bool {
	return combined.answerLine != nil && reachesToolServer(provider)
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
	if isMailbox(session.ID) && combined.exchange == nil {
		return fmt.Errorf("%s cannot be reached, because the program that delivers messages between sessions is not installed", session.ID)
	}
	if isMailbox(session.ID) || combined.hasJoinedExchange(session) {
		return combined.exchange.Send(session.ID, message)
	}
	if member, found := combined.memberOf(session); found {
		return member.Send(session, message)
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
		if reporter, reports := member.provider.(availabilityReporter); reports && !reporter.Available() {
			continue
		}
		if canStartSessions(member.provider) {
			return member.name, true
		}
	}
	return "", false
}

func canStartSessions(provider Provider) bool {
	return len(provider.StartCommand("probe", "probe")) > 0
}

func queuesMessages(provider Provider, session Session) bool {
	if combined, isCombined := provider.(combinedProvider); isCombined {
		member, found := combined.memberOf(session)
		if !found {
			return false
		}
		provider = member
	}
	queuer, queues := provider.(MessageQueuer)
	return queues && queuer.QueuesMessages()
}

func canChat(provider Provider, session Session) bool {
	if combined, isCombined := provider.(combinedProvider); isCombined {
		_, chats := combined.chatMemberOf(session)
		return chats
	}
	_, chats := provider.(chatProvider)
	return chats
}
