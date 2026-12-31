package events

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
)

const (
	defaultSearchLimit = 50
	maximumSearchLimit = 500
)

type searchInput struct {
	Query string `json:"query,omitempty" jsonschema:"words that must all appear in the summary or the detail; letters A to Z match in any case, other letters only in the case given"`
	Board string `json:"board,omitempty" jsonschema:"only events from this board or plugin, by its exact name"`
	Kind  string `json:"kind,omitempty" jsonschema:"only events of this exact kind, such as ci_failed"`
	Since string `json:"since,omitempty" jsonschema:"only events at or after this time, as RFC 3339"`
	Limit int    `json:"limit,omitempty" jsonschema:"how many events to return at most; default 50, at most 500"`

	IncludeData bool `json:"include_data,omitempty" jsonschema:"also return the structured record some events carry, such as what woke an operator turn, the tools it called, and the tokens it used"`
}

type foundEvent struct {
	Time    string `json:"time"`
	Board   string `json:"board"`
	RowKey  string `json:"row_key"`
	Kind    string `json:"kind"`
	Actor   string `json:"actor"`
	Summary string `json:"summary"`
	Detail  string `json:"detail"`

	Data json.RawMessage `json:"data,omitempty"`
}

func searchTool(history *lazyStore) plugin.Tool {
	return plugin.Tool{
		Name:        "search_events",
		Description: "Searches the history of board events (pull request, workflow, operator, and session events) that opr keeps on disk, newest first.",
		Input:       searchInput{},
		ReadOnly:    true,
		Run: func(call plugin.ToolCall) plugin.ToolResult {
			input := call.Arguments.(searchInput)
			filter, err := filterFor(input)
			if err != nil {
				return plugin.ToolError(err)
			}
			return plugin.ToolResult{Command: func() (any, error) {
				opened, err := history.use()
				if err != nil {
					return nil, fmt.Errorf("cannot search events: %w", err)
				}
				stored, err := opened.search(filter)
				if err != nil {
					return nil, fmt.Errorf("cannot search events: %w", err)
				}
				found := make([]foundEvent, len(stored))
				for index, row := range stored {
					found[index] = foundEvent{
						Time: row.Time.Format(time.RFC3339), Board: row.Board, RowKey: row.RowKey,
						Kind: row.Kind, Actor: row.Actor, Summary: row.Summary, Detail: row.Detail, Data: row.Data,
					}
				}
				return found, nil
			}}
		},
	}
}

func filterFor(input searchInput) (searchFilter, error) {
	filter := searchFilter{EventQuery: plugin.EventQuery{Limit: defaultSearchLimit}, words: strings.Fields(input.Query), withData: input.IncludeData}
	if input.Board != "" {
		filter.Boards = []string{input.Board}
	}
	if input.Kind != "" {
		filter.Kinds = []string{input.Kind}
	}
	if input.Since != "" {
		since, err := time.Parse(time.RFC3339, input.Since)
		if err != nil {
			return searchFilter{}, fmt.Errorf("since must be a time as RFC 3339, such as 2026-01-31T09:30:00Z, not %q", input.Since)
		}
		filter.Since = since
	}
	switch {
	case input.Limit < 0:
		return searchFilter{}, fmt.Errorf("limit must be at least 1, not %d", input.Limit)
	case input.Limit > maximumSearchLimit:
		filter.Limit = maximumSearchLimit
	case input.Limit > 0:
		filter.Limit = input.Limit
	}
	return filter, nil
}
