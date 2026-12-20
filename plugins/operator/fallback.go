package operator

import (
	"context"
	"errors"
	"fmt"
	"os"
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

	mutex     sync.Mutex
	limits    map[string]providerLimit
	answering string
}

type providerLimit struct {
	reason *UsageLimitError
	until  time.Time
}

func newFallbackProvider(candidates []namedProvider, publish func(events ...plugin.Event)) *fallbackProvider {
	return &fallbackProvider{candidates: candidates, publish: publish, now: time.Now, limits: map[string]providerLimit{}}
}

func (fallback *fallbackProvider) Wake(ctx context.Context, prompt string) (Reply, error) {
	fallback.mutex.Lock()
	defer fallback.mutex.Unlock()
	now := fallback.now()
	var skipped []*UsageLimitError
	var earliest time.Time
	for _, candidate := range fallback.candidates {
		if limit, limited := fallback.limits[candidate.name]; limited {
			if now.Before(limit.until) {
				skipped = append(skipped, limit.reason)
				if earliest.IsZero() || limit.until.Before(earliest) {
					earliest = limit.until
				}
				continue
			}
			delete(fallback.limits, candidate.name)
		}
		reply, err := candidate.provider.Wake(ctx, fallback.withHandoff(candidate.name, prompt, skipped, now))
		var limit *UsageLimitError
		if errors.As(err, &limit) {
			until := limit.ResetsAt
			if !until.After(now) {
				until = now.Add(limitWithoutResetPause)
			}
			fallback.limits[candidate.name] = providerLimit{reason: limit, until: until}
			skipped = append(skipped, limit)
			if earliest.IsZero() || until.Before(earliest) {
				earliest = until
			}
			continue
		}
		if err != nil {
			return Reply{}, err
		}
		fallback.announce(candidate.name, skipped)
		return reply, nil
	}
	return Reply{}, fmt.Errorf("every operator agent has reached its usage limit; the earliest is back at %s", describeMoment(earliest, now))
}

func (fallback *fallbackProvider) announce(name string, skipped []*UsageLimitError) {
	previous := fallback.answering
	fallback.answering = name
	if name == previous || (previous == "" && len(skipped) == 0) {
		return
	}
	summary := name + " is answering again"
	if len(skipped) > 0 {
		summary = skipped[0].Error() + "; " + name + " is answering"
	}
	fallback.publish(plugin.Event{Board: pluginName, Kind: eventProviderChanged, Summary: summary})
}

func (fallback *fallbackProvider) withHandoff(name, prompt string, skipped []*UsageLimitError, now time.Time) string {
	previous := fallback.answering
	if name == previous || (previous == "" && len(skipped) == 0) {
		return prompt
	}
	var handoff strings.Builder
	if previous == "" {
		previous = skipped[0].Provider
	}
	fmt.Fprintf(&handoff, "Another agent, %s, was answering until now.", previous)
	if len(skipped) > 0 {
		fmt.Fprintf(&handoff, " %s.", skipped[0].Error())
	} else {
		fmt.Fprintf(&handoff, " You are answering again.")
	}
	handoff.WriteString(" You do not remember its conversation.")
	var replies []string
	if fallback.recentReplies != nil {
		replies = fallback.recentReplies(handoffReplies)
	}
	if len(replies) > 0 {
		handoff.WriteString(" Its latest summaries of what it did:\n")
		for _, reply := range replies {
			fmt.Fprintf(&handoff, "- %s\n", shortened(reply, handoffReplyLength))
		}
	} else {
		handoff.WriteString("\n")
	}
	return handoff.String() + "\n" + prompt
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

func adoptSavedConversation(from, to string) error {
	if _, err := os.Stat(to); err == nil || !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(from, to); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
