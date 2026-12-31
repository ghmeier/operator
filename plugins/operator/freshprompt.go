package operator

import (
	"encoding/json"
	"fmt"
	"maps"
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

type promptPart struct {
	at       time.Time
	text     string
	required bool
}

func leaveOutOldest(parts []*promptPart) (leftOut bool) {
	var optional []*promptPart
	length := 0
	for _, part := range parts {
		if !part.required {
			optional = append(optional, part)
			length += utf8.RuneCountInString(part.text)
		}
	}
	slices.SortStableFunc(optional, func(first, second *promptPart) int { return first.at.Compare(second.at) })
	for _, part := range optional {
		if length <= historyLength {
			break
		}
		length -= utf8.RuneCountInString(part.text)
		part.text, leftOut = "", true
	}
	return leftOut
}

func freshPromptFor(now time.Time, events []plugin.Event, messages []string, droppedEvents int, openTodos []todo, known recollection) string {
	var parts []*promptPart
	write := func(format string, values ...any) {
		parts = append(parts, &promptPart{required: true, text: fmt.Sprintf(format, values...)})
	}
	separate := func(index int) {
		if index > 0 {
			write("\n")
		}
	}
	history := func(events []plugin.Event) {
		for _, event := range events {
			parts = append(parts, &promptPart{at: event.Time, required: event.Kind == eventMessage, text: historyLines(event, now)})
		}
	}
	turns := func(heading string, past []pastTurn) {
		if len(past) > 0 {
			write("\n%s, oldest first:\n", heading)
		}
		for _, turn := range past {
			at := eventTime(turn.event.Time, now)
			if len(turn.document.Messages) == 0 {
				parts = append(parts, &promptPart{at: turn.event.Time, text: at + " " + outcomeOf(turn)})
				continue
			}
			write("%s The user said:\n%s", at, indented(turn.document.Messages))
			parts = append(parts, &promptPart{at: turn.event.Time, text: "  You answered: " + outcomeOf(turn)})
		}
	}

	if known.historyFailure != nil {
		write("\nThe event history could not be read, so parts of it are missing below: %s\n", ui.FirstLineOfText(known.historyFailure.Error()))
	}
	turns("Your conversation with the user", known.conversation)
	turns("Your latest turns", known.earlierTurns)
	if len(known.pullRequests) > 0 {
		write("\nPull requests of this turn, as list_pull_requests gives them. A field or cell left out is empty or false:\n")
	}
	for index, about := range known.pullRequests {
		separate(index)
		write("%s\n", stateOf(about, known.pullRequestsKnown))
		history(about.history)
	}
	if known.pullRequestsLeftOut > 0 {
		write("\n%d more pull requests are not shown.\n", known.pullRequestsLeftOut)
	}
	if len(known.sessionHistories) > 0 {
		write("\nHistory of the sessions of this turn:\n")
	}
	for index, recalled := range known.sessionHistories {
		separate(index)
		if recalled.live {
			write("%s (ID %s)\n", recalled.session.Name, recalled.session.ID)
		} else {
			write("%s, which is not live\n", recalled.key)
		}
		history(recalled.history)
	}
	if leaveOutOldest(parts) {
		write("\nThe oldest history was left out to keep this short; search_events has it.\n")
	}

	var prompt strings.Builder
	writeTime(&prompt, now)
	writeTodos(&prompt, openTodos, known.liveSessionIDs(), true)
	writeSessions(&prompt, known)
	for _, part := range parts {
		prompt.WriteString(part.text)
	}
	prompt.WriteString("\n")
	writeDropped(&prompt, droppedEvents)
	writeStarting(&prompt, now, events, messages)
	return strings.TrimRight(prompt.String(), "\n") + "\n" + lookCloser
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
	name := about.pullRequest.URL
	if about.pullRequest.Number != 0 {
		name = pullRequestName(about.pullRequest) + " " + name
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
	encoded, _ := json.Marshal(pullrequests.SummaryOf(row))
	var fields map[string]any
	_ = json.Unmarshal(encoded, &fields)
	var written strings.Builder
	encoder := json.NewEncoder(&written)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(withoutEmpty(fields))
	return strings.TrimSpace(written.String())
}

func withoutEmpty(fields map[string]any) map[string]any {
	maps.DeleteFunc(fields, func(_ string, value any) bool {
		switch value := value.(type) {
		case []any:
			return len(value) == 0
		case map[string]any:
			return len(withoutEmpty(value)) == 0
		}
		return value == nil || value == "" || value == false
	})
	return fields
}
