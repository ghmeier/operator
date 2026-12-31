package plugin

import (
	"errors"
	"fmt"
	"time"
)

type EventQuery struct {
	Boards, RowKeys, Kinds, Actors []string
	ExceptKinds, Mentions          []string
	Since, Until                   time.Time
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

func (host *Host) SearchEvents(query EventQuery) ([]Event, error) {
	if len(host.histories) == 0 {
		return nil, errors.New("no plugin provides the event history")
	}
	return host.histories[0].search(query)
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
