package operator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ghmeier/operator/internal/plugin"
)

const (
	eventProviderChanged = "operator_provider_changed"

	limitWithoutResetPause = time.Hour
	handoffReplies         = 3
	handoffReplyLength     = 400
)

type namedProvider struct {
	name     string
	provider Provider
}

type fallbackProvider struct {
	candidates    []namedProvider
	publish       func(events ...plugin.Event)
	now           func() time.Time
	recentReplies func(count int) []string
	startsFresh   bool

	mutex     sync.Mutex
	limits    limitMarks
	answering string
}

type providerLimit struct {
	reason *UsageLimitError
	until  time.Time
}

type limitMarks map[string]providerLimit

func (marks limitMarks) active(name string, now time.Time) (providerLimit, bool) {
	limit, marked := marks[name]
	if marked && !now.Before(limit.until) {
		delete(marks, name)
		return providerLimit{}, false
	}
	return limit, marked
}

func (marks limitMarks) mark(name string, reason *UsageLimitError, now time.Time) providerLimit {
	until := reason.ResetsAt
	if !until.After(now) {
		until = now.Add(limitWithoutResetPause)
	}
	limit := providerLimit{reason: reason, until: until}
	marks[name] = limit
	return limit
}

func earliestReset(limits []providerLimit) time.Time {
	var earliest time.Time
	for _, limit := range limits {
		if earliest.IsZero() || limit.until.Before(earliest) {
			earliest = limit.until
		}
	}
	return earliest
}

func newFallbackProvider(candidates []namedProvider, publish func(events ...plugin.Event)) *fallbackProvider {
	return &fallbackProvider{candidates: candidates, publish: publish, now: time.Now, limits: limitMarks{}}
}

func (fallback *fallbackProvider) Wake(ctx context.Context, prompt string) (Reply, error) {
	fallback.mutex.Lock()
	defer fallback.mutex.Unlock()
	now := fallback.now()
	var skipped []providerLimit
	for _, candidate := range fallback.candidates {
		if limit, limited := fallback.limits.active(candidate.name, now); limited {
			skipped = append(skipped, limit)
			continue
		}
		reply, err := candidate.provider.Wake(ctx, fallback.withHandoff(candidate.name, prompt, skipped))
		var reason *UsageLimitError
		if errors.As(err, &reason) {
			skipped = append(skipped, fallback.limits.mark(candidate.name, reason, now))
			continue
		}
		if err != nil {
			return reply, err
		}
		fallback.announce(candidate.name, skipped)
		return reply, nil
	}
	return Reply{}, fmt.Errorf("every operator agent has reached its usage limit; the earliest is back at %s", describeMoment(earliestReset(skipped), now))
}

func (fallback *fallbackProvider) changesAnswering(name string, skipped []providerLimit) bool {
	return name != fallback.answering && (fallback.answering != "" || len(skipped) > 0)
}

func (fallback *fallbackProvider) announce(name string, skipped []providerLimit) {
	changed := fallback.changesAnswering(name, skipped)
	fallback.answering = name
	if !changed {
		return
	}
	summary := name + " is answering again"
	if len(skipped) > 0 {
		summary = skipped[0].reason.Error() + "; " + name + " is answering"
	}
	fallback.publish(plugin.Event{Board: pluginName, Kind: eventProviderChanged, Summary: summary})
}

func (fallback *fallbackProvider) withHandoff(name, prompt string, skipped []providerLimit) string {
	if fallback.startsFresh || !fallback.changesAnswering(name, skipped) {
		return prompt
	}
	var replies []string
	if fallback.recentReplies != nil {
		replies = fallback.recentReplies(handoffReplies)
	}
	previous := fallback.answering
	var reason *UsageLimitError
	if len(skipped) > 0 {
		reason = skipped[0].reason
		if previous == "" {
			previous = reason.Provider
		}
	}
	return handoffPrefix(previous, reason, replies) + "\n" + prompt
}

func handoffPrefix(previous string, reason *UsageLimitError, replies []string) string {
	var handoff strings.Builder
	fmt.Fprintf(&handoff, "Another agent, %s, was answering until now.", previous)
	if reason != nil {
		fmt.Fprintf(&handoff, " %s.", reason.Error())
	} else {
		handoff.WriteString(" You are answering again.")
	}
	handoff.WriteString(" You do not remember its conversation.")
	if len(replies) == 0 {
		handoff.WriteString("\n")
		return handoff.String()
	}
	handoff.WriteString(" Its latest summaries of what it did:\n")
	for _, reply := range replies {
		fmt.Fprintf(&handoff, "- %s\n", shortened(reply, handoffReplyLength))
	}
	return handoff.String()
}

func shortened(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit]) + "..."
}

func (loop *turnLoop) recentReplies(count int) []string {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	var replies []string
	for _, finished := range loop.finished {
		if finished.failure != "" || finished.reply == "" {
			continue
		}
		replies = append([]string{finished.reply}, replies...)
		if len(replies) == count {
			break
		}
	}
	return replies
}
