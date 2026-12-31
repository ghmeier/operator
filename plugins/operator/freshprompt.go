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
	toolInputLength     = 200
)

const (
	followedNote      = "a later turn finished after this failure"
	givenUpHeading    = "The user sent this, and it failed 3 times. Do not try it again unless the user asks. Add a to-do about it if none is listed, so that they hear of it:"
	unfinishedHeading = "The user sent this, and a turn failed or opr quit before finishing it. Part or all of it may already be done, so check search_events and the current state before doing any of it:"
	unknownStateNote  = "\nopr did not answer in time, so the state of sessions and pull requests is unknown.\n"
	restInSearch      = " (search_events has the rest)"
	olderInSearch     = "(search_events has older ones)\n"
)

type promptPart struct {
	at       time.Time
	section  int
	text     string
	required bool
	ofFailed bool
}

func leaveOutOldest(parts []*promptPart) {
	var optional []*promptPart
	length := 0
	for _, part := range parts {
		if !part.required {
			optional = append(optional, part)
			length += utf8.RuneCountInString(part.text)
		}
	}
	slices.SortStableFunc(optional, func(first, second *promptPart) int { return first.at.Compare(second.at) })
	leftOut := map[*promptPart]bool{}
	for _, part := range optional {
		if length <= historyLength {
			break
		}
		length -= utf8.RuneCountInString(part.text)
		leftOut[part] = true
	}
	said := map[int]bool{}
	for _, part := range parts {
		if !leftOut[part] {
			continue
		}
		part.text = ""
		if !said[part.section] {
			part.text, said[part.section] = "(older history is left out here to keep this short; search_events has it)\n", true
		}
	}
}

func freshPromptFor(now time.Time, events []plugin.Event, messages []string, droppedEvents int, openTodos []todo, known recollection) string {
	var parts []*promptPart
	section := 0
	write := func(format string, values ...any) {
		parts = append(parts, &promptPart{required: true, text: fmt.Sprintf(format, values...)})
	}
	separate := func(index int) {
		if index > 0 {
			write("\n")
		}
	}
	optional := func(at time.Time, required bool, text string) {
		parts = append(parts, &promptPart{at: at, section: section, required: required, text: text})
	}
	history := func(recalled recalledHistory) {
		section++
		if recalled.olderMessages {
			write("Earlier messages are not listed " + olderInSearch)
		}
		if recalled.olderEvents {
			write("Earlier events are not listed " + olderInSearch)
		}
		for _, event := range recalled.events {
			optional(event.Time, slices.Contains(messageKinds(), event.Kind), historyLines(event, now, known.acting))
		}
	}
	turns := func(heading string, past pastTurns, conversation bool) {
		section++
		if len(past.turns) > 0 {
			write("\n%s, oldest first:\n", heading)
		}
		if past.older {
			write("Earlier turns are not listed " + olderInSearch)
		}
		for _, turn := range past.turns {
			if turn.event.Kind == eventFailed {
				parts = append(parts, failedTurnParts(turn, section, now)...)
				continue
			}
			text := eventTime(turn.event.Time, now) + " " + replyOf(turn.event) + "\n"
			if len(turn.document.Messages) > 0 {
				text = fmt.Sprintf("%s The user said:\n%s  You answered: %s\n", eventTime(turn.event.Time, now), indented(turn.document.Messages), replyOf(turn.event))
			}
			optional(turn.event.Time, conversation, text)
		}
	}

	if known.historyFailure != nil {
		write("\nThe event history could not be read, so parts of it are missing below: %s\n", ui.FirstLineOfText(known.historyFailure.Error()))
	}
	turns("Your conversation with the user", known.conversation, true)
	turns("Your latest turns", known.earlierTurns, false)
	if len(known.pullRequests) > 0 {
		write("\nPull requests of this turn, as list_pull_requests gives them. A field or cell left out is empty or false:\n")
	}
	for index, about := range known.pullRequests {
		separate(index)
		write("%s\n", stateOf(about, known.pullRequestsKnown))
		history(about.history)
	}
	if known.pullRequestsLeftOut > 0 {
		write("\n%d more pull requests are not shown; list_pull_requests and search_events have them.\n", known.pullRequestsLeftOut)
	}
	if len(known.sessionHistories) > 0 {
		write("\nHistory of the sessions of this turn:\n")
	}
	for index, recalled := range known.sessionHistories {
		separate(index)
		switch {
		case recalled.live:
			write("%s (ID %s)\n", recalled.session.Name, recalled.session.ID)
		case known.sessionsKnown:
			write("%s, which is not live\n", recalled.key)
		default:
			write("%s\n", recalled.key)
		}
		history(recalled.history)
	}
	ofFailed := func(part *promptPart) bool { return part.ofFailed }
	leaveOutOldest(slices.DeleteFunc(slices.Clone(parts), ofFailed))
	leaveOutOldest(slices.DeleteFunc(slices.Clone(parts), func(part *promptPart) bool { return !ofFailed(part) }))

	var prompt strings.Builder
	writeTime(&prompt, now)
	writeTodos(&prompt, openTodos, known.liveSessionIDs(), true)
	writeSessions(&prompt, known)
	for _, part := range parts {
		prompt.WriteString(part.text)
	}
	prompt.WriteString("\n")
	if len(known.unfinished) > 0 {
		prompt.WriteString(unfinishedHeading + "\n")
		for _, unfinished := range known.unfinished {
			fmt.Fprintf(&prompt, "%s\n", eventTime(unfinished.event.Time, now))
			writeIndented(&prompt, unfinished.event.Detail)
			prompt.WriteString(actedLines(unfinished.acted))
		}
		prompt.WriteString("\n")
	}
	if len(known.givenUp) > 0 {
		prompt.WriteString(givenUpHeading + "\n")
		for _, message := range known.givenUp {
			fmt.Fprintf(&prompt, "%s\n", eventTime(message.event.Time, now))
			writeIndented(&prompt, historyText(message.event.Detail, historyDetailLength))
			prompt.WriteString(actedLines(message.acted))
		}
		prompt.WriteString("\n")
	}
	writeDropped(&prompt, droppedEvents)
	if droppedEvents > 0 {
		prompt.WriteString("search_events has the dropped ones.\n\n")
	}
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

func historyText(text string, limit int) string {
	short := shortened(text, limit)
	if short == strings.Join(strings.Fields(text), " ") {
		return short
	}
	return short + restInSearch
}

func replyOf(event plugin.Event) string {
	if event.Kind == eventFailed {
		return "the turn failed: " + historyText(event.Detail, historyReplyLength)
	}
	return historyText(event.Detail, historyReplyLength)
}

func failedTurnParts(past pastTurn, section int, now time.Time) []*promptPart {
	part := func(at time.Time, text string) *promptPart {
		return &promptPart{at: at, section: section, ofFailed: true, text: text}
	}
	header := eventTime(past.event.Time, now) + " " + replyOf(past.event) + "\n" + actedLines(past.document.ToolUses)
	if past.followed {
		header += "    " + followedNote + "\n"
	}
	parts := []*promptPart{part(past.event.Time, header)}
	for _, woke := range past.document.WokenBy {
		var text strings.Builder
		if past.followed {
			fmt.Fprintf(&text, "    it was started by %s %s\n", woke.Kind, historyText(woke.Summary, historyDetailLength))
		} else {
			fmt.Fprintf(&text, "    it was started by %s %s\n", woke.Kind, woke.Summary)
			if detail := strings.TrimSpace(woke.Detail); detail != "" {
				if runes := []rune(detail); len(runes) > historyLength/2 {
					detail = string(runes[:historyLength/2]) + restInSearch
				}
				for line := range strings.SplitSeq(detail, "\n") {
					fmt.Fprintf(&text, "        %s\n", line)
				}
			}
		}
		parts = append(parts, part(woke.Time, text.String()))
	}
	return parts
}

func actedLines(uses []ToolUse) string {
	var lines strings.Builder
	for _, use := range uses {
		outcome := "it had called"
		if use.Failed {
			outcome = "it had tried, and failed,"
		}
		fmt.Fprintf(&lines, "    %s %s %s\n", outcome, use.Name, shortened(use.Input, toolInputLength))
	}
	return lines.String()
}

func sentBy(event plugin.Event) string {
	if !slices.Contains(messageKinds(), event.Kind) || event.Actor == "" {
		return ""
	}
	if event.Actor == agentsessions.ActorPerson {
		return "by the user "
	}
	return "by an agent "
}

func historyLines(event plugin.Event, now time.Time, acting func(uses []ToolUse) []ToolUse) string {
	line := eventTime(event.Time, now) + " " + event.Kind + " " + sentBy(event)
	if event.Kind == eventFailed {
		var document turnDocument
		_ = json.Unmarshal(event.Data, &document)
		return line + replyOf(event) + "\n" + actedLines(acting(document.ToolUses))
	}
	if event.Kind == eventTurn {
		return line + replyOf(event) + "\n"
	}
	summary := shortened(event.Summary, historyDetailLength)
	detail := shortened(event.Detail, historyDetailLength)
	whole := historyText(event.Detail, historyDetailLength)
	opening, rest, found := strings.Cut(event.Summary, ": ")
	switch {
	case detail == "":
		return line + summary + "\n"
	case strings.HasPrefix(detail, summary):
		return line + whole + "\n"
	case found && strings.HasPrefix(detail, shortened(rest, historyDetailLength)):
		return line + opening + ": " + whole + "\n"
	}
	return line + summary + "\n    " + whole + "\n"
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
	status := string(session.Status)
	if session.Status == agentsessions.StatusBlocked && session.WaitingFor != "" {
		status = "blocked, waits for the user: " + shortened(session.WaitingFor, historyDetailLength)
	}
	if !session.Limited {
		return status
	}
	limited := "limited"
	if !session.LimitedUntil.IsZero() {
		limited += " until " + session.LimitedUntil.Local().Format("2006-01-02 15:04")
	}
	if session.Status == agentsessions.StatusBlocked {
		return status + "; " + limited
	}
	return limited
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
		return name + ": its state is unknown, because the pull request board could not be read."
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
