package operator

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
	"github.com/ghmeier/operator/plugins/agentsessions"
)

const idleReply = "Nothing to do"

type turn struct {
	sequence int
	started  time.Time
	messages []string
	reply    string
	toolUses []ToolUse
	failure  string
	event    plugin.Event
}

func (finished turn) summary() string {
	if finished.failure != "" {
		return "Failed: " + ui.FirstLineOfText(finished.failure)
	}
	if summary := ui.FirstLineOfText(finished.reply); summary != "" {
		return summary
	}
	return "no reply"
}

type turnDocument struct {
	WokenBy         []wakingEvent `json:"woken_by"`
	Messages        []string      `json:"messages"`
	ToolUses        []ToolUse     `json:"tool_uses"`
	Provider        string        `json:"provider"`
	Model           string        `json:"model"`
	ConversationID  string        `json:"conversation_id"`
	Usage           Usage         `json:"usage"`
	DurationSeconds float64       `json:"duration_seconds"`
	UsageLimited    bool          `json:"usage_limited"`
}

func isIdle(event plugin.Event) bool {
	if event.Kind != eventTurn || event.Actor == agentsessions.ActorPerson || !strings.HasPrefix(strings.TrimSpace(event.Detail), idleReply) {
		return false
	}
	var document turnDocument
	_ = json.Unmarshal(event.Data, &document)
	return len(document.ToolUses) == 0
}

type wakingEvent struct {
	Time    time.Time `json:"time"`
	Board   string    `json:"board"`
	Kind    string    `json:"kind"`
	RowKey  string    `json:"row_key"`
	Summary string    `json:"summary"`
	Detail  string    `json:"detail"`
}

func turnData(events []plugin.Event, messages []string, reply Reply, duration time.Duration, failure error) json.RawMessage {
	wokenBy := make([]wakingEvent, len(events))
	for index, event := range events {
		wokenBy[index] = wakingEvent{Time: event.Time, Board: event.Board, Kind: event.Kind, RowKey: event.RowKey, Summary: event.Summary, Detail: event.Detail}
	}
	var limit *UsageLimitError
	data, _ := json.Marshal(turnDocument{
		WokenBy: wokenBy, Messages: append([]string{}, messages...), ToolUses: append([]ToolUse{}, reply.ToolUses...),
		Provider: reply.Provider, Model: reply.Model, ConversationID: reply.ConversationID, Usage: reply.Usage,
		DurationSeconds: duration.Seconds(), UsageLimited: errors.As(failure, &limit),
	})
	return data
}
