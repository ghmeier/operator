package agentsessions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/registry"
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

	exchange   Exchange
	answerLine func(sessionName string) string
}

func (combined combinedProvider) Sessions() ([]Session, error) {
	sessions, _, err := combined.answeredSessions()
	return sessions, err
}

func (combined combinedProvider) answeredSessions() (sessions []Session, unanswered error, err error) {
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
	var unrelayed []Session
	var errs []error
	for index, member := range combined.members {
		if failures[index] != nil {
			errs = append(errs, failures[index])
			continue
		}
		for _, session := range results[index] {
			session.Provider = member.name
			sessions = append(sessions, session)
			if !combined.asksForAnswers(member.provider) {
				unrelayed = append(unrelayed, session)
			}
		}
	}
	if len(errs) == len(combined.members) {
		return nil, nil, errors.Join(errs...)
	}
	onlyInExchange, exchangeFailure := combined.sessionsOnlyInExchange(sessions)
	sessions = append(sessions, onlyInExchange...)
	combined.clearPassedLimits(sessions)
	if combined.replies != nil {
		combined.replies.publishNewReplies(unrelayed)
	}
	return sessions, errors.Join(append(errs, exchangeFailure)...), nil
}

func (combined combinedProvider) clearPassedLimits(sessions []Session) {
	now := time.Now()
	if combined.now != nil {
		now = combined.now()
	}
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

func (combined combinedProvider) sessionsOnlyInExchange(listed []Session) ([]Session, error) {
	if combined.exchange == nil {
		return nil, nil
	}
	joined, err := combined.exchange.Sessions()
	if err != nil {
		return nil, err
	}
	others := slices.DeleteFunc(slices.Clone(joined), func(session Session) bool { return slices.ContainsFunc(listed, withID(session.ID)) })
	for index := range others {
		others[index].Provider = exchangeName
	}
	return others, nil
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
