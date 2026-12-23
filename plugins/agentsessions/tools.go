package agentsessions

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

const EventSessionReply = "session_reply"

type replyLineProvider struct {
	Provider
	line func(sessionName string) string
}

func (provider replyLineProvider) Send(session Session, message string) error {
	return provider.Provider.Send(session, strings.TrimRight(message, "\n")+"\n\n"+provider.line(session.Name))
}

func (provider replyLineProvider) QueuesMessages() bool {
	queuer, queues := provider.Provider.(MessageQueuer)
	return queues && queuer.QueuesMessages()
}

func (provider replyLineProvider) Available() bool {
	reporter, reports := provider.Provider.(availabilityReporter)
	return !reports || reporter.Available()
}

func answerLine(sessionName string) string {
	return fmt.Sprintf("To answer, call the opr tool reply with session %q. "+
		"Do not answer with SendMessage: this message came through a relay that has already exited, and sessions with names like opr-… are unrelated. "+
		"If you do not have the opr reply tool, tell the user your answer instead.", sessionName)
}

func tools(provider Provider) []plugin.Tool {
	return []plugin.Tool{
		{
			Name:        "list_sessions",
			Description: "Lists the live agent sessions: id, provider, name, repository, branch, status, when each was last active, the pull requests each has mentioned, the documents, as the agent plans board names them, and, when the provider knows them, its page and its last reply. A session that stopped at its usage limit has limited true and, when known, limited_until.",
			ReadOnly:    true,
			Run: func(plugin.ToolCall) plugin.ToolResult {
				return plugin.ToolResult{Command: func() (any, error) { return listSessions(provider) }}
			},
		},
		{
			Name:        "message_session",
			Description: "Sends a message to a live agent session, by the id that list_sessions reports. A session whose provider queues messages answers queued_for instead of sent_to: the message waits until that session is next opened.",
			Input:       messageSessionInput{},
			Run: func(call plugin.ToolCall) plugin.ToolResult {
				input := call.Arguments.(messageSessionInput)
				return plugin.ToolResult{Command: func() (any, error) { return messageSession(provider, input) }}
			},
		},
	}
}

func replyTool(host *plugin.Host) plugin.Tool {
	return plugin.Tool{
		Name:        "reply",
		Description: "Answers a message that opr sent to this session. It shows the answer in opr, where the person and any watching agent see it.",
		Input:       replyInput{},
		Run: func(call plugin.ToolCall) plugin.ToolResult {
			return publishReply(host, call.Arguments.(replyInput))
		},
	}
}

type sessionSummary struct {
	ID           string     `json:"id"`
	Provider     string     `json:"provider"`
	Name         string     `json:"name"`
	Repository   string     `json:"repository"`
	Branch       string     `json:"branch"`
	Status       Status     `json:"status"`
	LastActive   time.Time  `json:"last_active"`
	PullRequests []string   `json:"pull_requests"`
	Documents    []string   `json:"documents"`
	URL          string     `json:"url,omitempty"`
	LastReply    string     `json:"last_reply,omitempty"`
	Limited      bool       `json:"limited"`
	LimitedUntil *time.Time `json:"limited_until,omitempty"`
}

func listSessions(provider Provider) (any, error) {
	sessions, err := provider.Sessions()
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(sessions, func(first, second Session) int { return second.LastActive.Compare(first.LastActive) })
	summaries := make([]sessionSummary, len(sessions))
	for index, session := range sessions {
		mentioned := make([]string, len(session.PullRequests))
		for position, reference := range session.PullRequests {
			mentioned[position] = fmt.Sprintf("%s#%d", reference.Repository, reference.Number)
		}
		documents := make([]string, len(session.Documents))
		for position, reference := range session.Documents {
			documents[position] = reference.String()
		}
		var limitedUntil *time.Time
		if session.Limited && !session.LimitedUntil.IsZero() {
			limitedUntil = &session.LimitedUntil
		}
		summaries[index] = sessionSummary{
			ID: session.ID, Provider: session.Provider, Name: session.Name, Repository: session.Repository, Branch: session.Branch,
			Status: session.Status, LastActive: session.LastActive, PullRequests: mentioned, Documents: documents,
			URL: session.URL, LastReply: session.LastReply.Text, Limited: session.Limited, LimitedUntil: limitedUntil,
		}
	}
	return summaries, nil
}

type messageSessionInput struct {
	SessionID string `json:"session_id" jsonschema:"the id of the session, as list_sessions reports it"`
	Message   string `json:"message" jsonschema:"what to tell the session"`
}

func messageSession(provider Provider, input messageSessionInput) (any, error) {
	if strings.TrimSpace(input.Message) == "" {
		return nil, fmt.Errorf("the message is empty")
	}
	sessions, err := provider.Sessions()
	if err != nil {
		return nil, err
	}
	position := slices.IndexFunc(sessions, func(session Session) bool { return session.ID == input.SessionID })
	if position < 0 {
		return nil, fmt.Errorf("there is no live session with the id %q; list_sessions has the live ones", input.SessionID)
	}
	if err := provider.Send(sessions[position], input.Message); err != nil {
		return nil, err
	}
	if queuesMessages(provider, sessions[position]) {
		return map[string]any{"queued_for": sessions[position].Name}, nil
	}
	return map[string]any{"sent_to": sessions[position].Name}, nil
}

type replyInput struct {
	Session     string `json:"session" jsonschema:"your session name, as the message that asked for the reply gave it"`
	Message     string `json:"message" jsonschema:"the answer"`
	PullRequest string `json:"pull_request,omitempty" jsonschema:"the URL of the pull request the answer is about, if any"`
}

func publishReply(host *plugin.Host, input replyInput) plugin.ToolResult {
	message := strings.TrimSpace(input.Message)
	if input.Session == "" || message == "" {
		return plugin.ToolError(fmt.Errorf("a reply needs a session and a message"))
	}
	detail := message
	if input.PullRequest != "" {
		detail += "\n\nPull request: " + input.PullRequest
	}
	host.Publish(plugin.Event{Board: pluginName, Kind: EventSessionReply, Summary: input.Session + ": " + ui.FirstLineOfText(message), Detail: detail})
	return plugin.ToolResult{Value: map[string]any{"published": true}}
}
