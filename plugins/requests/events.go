package requests

import (
	"fmt"

	"github.com/ghmeier/operator/internal/plugin"
)

const (
	EventOpened        = "opened"
	EventClosed        = "closed"
	EventStatusChanged = "status_changed"
)

func (board *requestsBoard) changes(previous, current plugin.Row) []plugin.Event {
	switch {
	case previous == nil && current == nil:
		return nil
	case previous == nil:
		row := current.(Row)
		if board.isFromFirstListing(row.Key()) {
			return nil
		}
		return []plugin.Event{eventAbout(row, EventOpened, fmt.Sprintf("opened %q", row.Request.Title))}
	case current == nil:
		return []plugin.Event{eventAbout(previous.(Row), EventClosed, "closed or no longer listed")}
	}
	row := current.(Row)
	before, after := previous.(Row).Request.Status, row.Request.Status
	if before == after || before == "" || after == "" {
		return nil
	}
	return []plugin.Event{eventAbout(row, EventStatusChanged, fmt.Sprintf("status changed from %s to %s", before, after))}
}

func (board *requestsBoard) isFromFirstListing(url string) bool {
	board.mutex.Lock()
	defer board.mutex.Unlock()
	return board.fromFirstListing[url]
}

func eventAbout(row Row, kind, text string) plugin.Event {
	return plugin.Event{
		Board:   BoardName,
		RowKey:  row.Key(),
		Kind:    kind,
		Summary: row.Request.ID + ": " + text,
		Row:     row,
	}
}
