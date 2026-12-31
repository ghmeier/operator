package operator

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
	"github.com/ghmeier/operator/plugins/agentsessions"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

const (
	historyDetailLength = 600
	historyReplyLength  = 1200
	historyLength       = 40_000
)

var errNoHistory = errors.New("no plugin provides the event history")

type historyText struct {
	at       time.Time
	text     string
	required bool
	leftOut  bool
}

func (entry *historyText) String() string {
	if entry.leftOut {
		return ""
	}
	return entry.text
}

type historyBudget struct{ entries []*historyText }

func (budget *historyBudget) entry(at time.Time, required bool, text string) *historyText {
	added := &historyText{at: at, required: required, text: text}
	budget.entries = append(budget.entries, added)
	return added
}

func (budget *historyBudget) leaveOutOldest() (leftOut bool) {
	var optional []*historyText
	length := 0
	for _, entry := range budget.entries {
		if !entry.required {
			optional = append(optional, entry)
			length += utf8.RuneCountInString(entry.text)
		}
	}
	slices.SortStableFunc(optional, func(first, second *historyText) int { return first.at.Compare(second.at) })
	for _, entry := range optional {
		if length <= historyLength {
			break
		}
		length -= utf8.RuneCountInString(entry.text)
		entry.leftOut, leftOut = true, true
	}
	return leftOut
}

func freshPromptFor(now time.Time, events []plugin.Event, messages []string, droppedEvents int, openTodos []todo, known recollection) string {
	var budget historyBudget
	var parts []*historyText
	write := func(format string, values ...any) {
		parts = append(parts, &historyText{text: fmt.Sprintf(format, values...)})
	}
	history := func(events []plugin.Event) {
		for _, event := range events {
			parts = append(parts, budget.entry(event.Time, event.Kind == eventMessage, historyLines(event, now)))
		}
	}
	turns := func(heading string, past []pastTurn) {
		if len(past) > 0 {
			write("\n%s, oldest first:\n", heading)
		}
		for _, turn := range past {
			at := eventTime(turn.event.Time, now)
			if len(turn.document.Messages) == 0 {
				parts = append(parts, budget.entry(turn.event.Time, false, at+" "+outcomeOf(turn)))
				continue
			}
			write("%s The user said:\n%s", at, indented(turn.document.Messages))
			parts = append(parts, budget.entry(turn.event.Time, false, "  You answered: "+outcomeOf(turn)))
		}
	}

	if known.historyFailure != nil {
		write("\nThe event history could not be read, so parts of it are missing below: %s\n", ui.FirstLineOfText(known.historyFailure.Error()))
	}
	turns("Your conversation with the user", known.conversation)
	turns("Your latest turns", known.earlierTurns)
	if len(known.pullRequests) > 0 {
		write("\nPull requests of this turn:\n")
	}
	for _, about := range known.pullRequests {
		write("\n%s\n", stateOf(about, known.pullRequestsKnown))
		history(about.history)
	}
	if known.pullRequestsLeftOut > 0 {
		write("\n%d more pull requests are not shown.\n", known.pullRequestsLeftOut)
	}
	if len(known.sessionHistories) > 0 {
		write("\nHistory of the sessions of this turn:\n")
	}
	for _, recalled := range known.sessionHistories {
		if recalled.live {
			write("\n%s (ID %s)\n", recalled.session.Name, recalled.session.ID)
		} else {
			write("\n%s, which is not live\n", recalled.key)
		}
		history(recalled.history)
	}
	if budget.leaveOutOldest() {
		write("\nThe oldest history was left out to keep this short; search_events has it.\n")
	}

	var prompt strings.Builder
	writeTime(&prompt, now)
	writeTodos(&prompt, openTodos, known.liveSessionIDs(), true)
	writeSessions(&prompt, known)
	for _, part := range parts {
		prompt.WriteString(part.String())
	}
	prompt.WriteString("\n")
	writeDropped(&prompt, droppedEvents)
	writeStarting(&prompt, now, events, messages)
	prompt.WriteString(lookCloser)
	return prompt.String()
}

func indented(messages []string) string {
	var said strings.Builder
	for _, message := range messages {
		writeIndented(&said, message)
	}
	return said.String()
}

func replyOf(event plugin.Event) string {
	if event.Kind == eventFailed {
		return "the turn failed: " + shortened(event.Detail, historyReplyLength)
	}
	return shortened(event.Detail, historyReplyLength)
}

func outcomeOf(past pastTurn) string {
	outcome := replyOf(past.event) + "\n"
	if past.event.Kind != eventFailed {
		return outcome
	}
	for _, woke := range past.document.WokenBy {
		outcome += "    it was started by " + woke.Kind + " " + shortened(woke.Summary, historyDetailLength) + "\n"
	}
	return outcome
}

func historyLines(event plugin.Event, now time.Time) string {
	line := eventTime(event.Time, now) + " " + event.Kind + " "
	if event.Kind == eventTurn || event.Kind == eventFailed {
		return line + replyOf(event) + "\n"
	}
	summary := shortened(event.Summary, historyDetailLength)
	detail := shortened(event.Detail, historyDetailLength)
	opening, rest, found := strings.Cut(event.Summary, ": ")
	switch {
	case detail == "":
		return line + summary + "\n"
	case strings.HasPrefix(detail, summary):
		return line + detail + "\n"
	case found && strings.HasPrefix(detail, shortened(rest, historyDetailLength)):
		return line + opening + ": " + detail + "\n"
	}
	return line + summary + "\n    " + detail + "\n"
}

func writeSessions(prompt *strings.Builder, known recollection) {
	switch {
	case !known.sessionsKnown:
		prompt.WriteString("\nWhich sessions are live is not known yet; list_sessions says.\n")
		return
	case len(known.sessions) == 0:
		prompt.WriteString("\nNo session is live.\n")
		return
	}
	prompt.WriteString("\nLive sessions (ID | name | status | repository and branch | works on):\n")
	for _, session := range known.sessions {
		fields := []string{
			session.ID, session.Name, sessionStatus(session),
			strings.TrimSpace(session.Repository + " " + session.Branch), strings.Join(session.WorkNames(), ", "),
		}
		fmt.Fprintf(prompt, "%s\n", strings.TrimRight(strings.Join(fields, " | "), " |"))
	}
}

func sessionStatus(session agentsessions.Session) string {
	switch {
	case session.Limited && !session.LimitedUntil.IsZero():
		return "limited until " + session.LimitedUntil.Local().Format("2006-01-02 15:04")
	case session.Limited:
		return "limited"
	case session.Status == agentsessions.StatusBlocked && session.WaitingFor != "":
		return "blocked, waits for the user: " + shortened(session.WaitingFor, historyDetailLength)
	}
	return string(session.Status)
}

func stateOf(about recalledPullRequest, boardLoaded bool) string {
	name := about.url
	if about.pullRequest.Number != 0 {
		name = pullRequestName(about.pullRequest) + " " + about.url
	}
	switch {
	case about.onBoard != nil:
		return compactSummary(*about.onBoard)
	case !boardLoaded:
		return name + ": its state is not known, because the pull request board has not loaded."
	}
	return name + " is no longer on the board."
}

func pullRequestName(pullRequest pullrequests.PullRequest) string {
	return fmt.Sprintf("%s#%d", pullRequest.Repository.FullName(), pullRequest.Number)
}

func compactSummary(row plugin.ToolRow) string {
	encoded, err := json.Marshal(pullrequests.SummaryOf(row))
	if err != nil {
		return row.Row.Key()
	}
	var fields map[string]any
	if json.Unmarshal(encoded, &fields) != nil {
		return row.Row.Key()
	}
	withoutEmpty(fields)
	var written bytes.Buffer
	encoder := json.NewEncoder(&written)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(fields) != nil {
		return row.Row.Key()
	}
	return strings.TrimSpace(written.String())
}

func withoutEmpty(fields map[string]any) {
	for name, value := range fields {
		switch value := value.(type) {
		case nil:
			delete(fields, name)
		case string:
			if value == "" {
				delete(fields, name)
			}
		case bool:
			if !value {
				delete(fields, name)
			}
		case []any:
			if len(value) == 0 {
				delete(fields, name)
			}
		case map[string]any:
			withoutEmpty(value)
			if len(value) == 0 {
				delete(fields, name)
			}
		}
	}
}
