package plugin

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type EventQuery struct {
	Boards, RowKeys, Kinds, Actors []string
	Mentions                       []string
	Since                          time.Time
	Limit                          int
}

type EventSearch func(EventQuery) ([]Event, error)

type pendingHistory struct {
	plugin string
	search EventSearch
}

func (host *Host) ProvideEventHistory(search EventSearch) {
	host.histories = append(host.histories, pendingHistory{plugin: host.current, search: search})
}

func (host *Host) EventHistory() (EventSearch, bool) {
	if len(host.histories) == 0 {
		return nil, false
	}
	return host.histories[0].search, true
}

func (host *Host) validateEventHistory() error {
	for _, added := range host.histories {
		if added.search == nil {
			return fmt.Errorf("plugin %q provides the event history without a function", added.plugin)
		}
	}
	if len(host.histories) > 1 {
		return fmt.Errorf("plugins %q and %q both provide the event history", host.histories[0].plugin, host.histories[1].plugin)
	}
	return nil
}

func MentionsAsWhole(text, mention string) bool {
	text, mention = strings.ToLower(text), strings.ToLower(mention)
	if mention == "" {
		return false
	}
	for start := 0; ; {
		found := strings.Index(text[start:], mention)
		if found < 0 {
			return false
		}
		from := start + found
		before, _ := utf8.DecodeLastRuneInString(text[:from])
		after, _ := utf8.DecodeRuneInString(text[from+len(mention):])
		if !isLetterOrDigit(before) && !isLetterOrDigit(after) {
			return true
		}
		start = from + 1
	}
}

func isLetterOrDigit(character rune) bool {
	return unicode.IsLetter(character) || unicode.IsDigit(character)
}
