package agentsessions

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentplans"
	"github.com/ghmeier/operator/plugins/pullrequests"
	"github.com/ghmeier/operator/plugins/requests"
)

const startCooldown = 10 * time.Minute

type sessionStarter struct {
	provider      combinedProvider
	windowCommand []string
	now           func() time.Time

	mutex     sync.Mutex
	startedAt map[string]time.Time
}

func newSessionStarter(provider combinedProvider, windowCommand []string, now func() time.Time) *sessionStarter {
	return &sessionStarter{provider: provider, windowCommand: windowCommand, now: now, startedAt: map[string]time.Time{}}
}

type startSessionInput struct {
	PullRequest string `json:"pull_request,omitempty" jsonschema:"the pull request's URL, as list_pull_requests reports it"`
	Request     string `json:"request,omitempty" jsonschema:"the request's URL, as list_requests reports it"`
	Repository  string `json:"repository,omitempty" jsonschema:"a repository name as the boards show it, such as gazebo; alone, or with file for a document"`
	File        string `json:"file,omitempty" jsonschema:"with repository: a document as the agent plans board and read_document name it"`
	Provider    string `json:"provider,omitempty" jsonschema:"which agent starts the session: one of [agent_sessions] providers that can start sessions; empty means the first"`
	Prompt      string `json:"prompt" jsonschema:"what happened and what the session should do"`
}

type startTarget struct {
	provider     string
	repository   string
	checkout     string
	sessionName  string
	subject      string
	introduction string
	cooldownKey  string
	details      string
	result       map[string]any
	worksOn      func(Session) bool
	byAgent      bool
}

func (starter *sessionStarter) tool() plugin.Tool {
	return plugin.Tool{
		Name:        "start_session",
		Description: "Opens a new terminal tab with an agent session for a pull request, a request, a document the agent plans board lists, or a repository, in its checkout, when no live session works on it, with the first provider or the one named by provider. A session for a request is given its title, its description, and the branch to work on after your prompt; start one only when the user asks for that request. Once a session exists, use message_session instead.",
		Input:       startSessionInput{},
		Run:         starter.run,
	}
}

func refuseStart(format string, arguments ...any) plugin.ToolResult {
	return plugin.ToolError(fmt.Errorf(format+"; no session was started", arguments...))
}

func (starter *sessionStarter) run(call plugin.ToolCall) plugin.ToolResult {
	input := call.Arguments.(startSessionInput)
	if len(starter.windowCommand) == 0 {
		return refuseStart("set [%s] window_command to the command that opens a terminal window", pluginName)
	}
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" {
		return refuseStart("the prompt is empty")
	}
	member, err := starter.startingMember(input.Provider)
	if err != nil {
		return refuseStart("%v", err)
	}
	target, err := starter.resolve(call, input, prompt)
	if err != nil {
		return refuseStart("%v", err)
	}
	target.provider = member.name
	target.byAgent = true
	start, err := starter.claimed(target, prompt)
	if err != nil {
		return refuseStart("%v", err)
	}
	return plugin.ToolResult{Command: start}
}

func (starter *sessionStarter) claimed(target startTarget, prompt string) (func() (any, error), error) {
	if startedAt, recent := starter.claim(target.cooldownKey); recent {
		return nil, fmt.Errorf("opr started a session for %s at %s, and it may still be starting", target.subject, startedAt.Format("15:04"))
	}
	return func() (any, error) {
		result, err := starter.start(target, prompt)
		if err != nil {
			starter.release(target.cooldownKey)
		}
		return result, err
	}, nil
}

func (starter *sessionStarter) resolve(call plugin.ToolCall, input startSessionInput, prompt string) (startTarget, error) {
	switch {
	case input.PullRequest != "" && (input.Request != "" || input.Repository != "" || input.File != ""),
		input.Request != "" && (input.Repository != "" || input.File != ""):
		return startTarget{}, errors.New("give only one of pull_request, request, or repository with an optional file")
	case input.Request != "":
		return requestTarget(call, input.Request)
	case input.PullRequest != "":
		return pullRequestTarget(call, input.PullRequest)
	case input.Repository != "" && input.File != "":
		return documentTarget(call, input.Repository, input.File)
	case input.Repository != "":
		return starter.repositoryTarget(call, input.Repository, prompt)
	case input.File != "":
		return startTarget{}, errors.New("file needs a repository")
	default:
		return startTarget{}, errors.New("give a pull_request, a request, a repository with a file, or a repository")
	}
}

func pullRequestTarget(call plugin.ToolCall, url string) (startTarget, error) {
	for _, toolRow := range call.Rows(pullrequests.BoardName) {
		row := toolRow.Row.(pullrequests.Row)
		if row.PullRequest.URL != url {
			continue
		}
		if !row.AgentsMayChange {
			return startTarget{}, fmt.Errorf("%s is outside the tiers agents may change: [pull_requests] agent_tiers does not include it", url)
		}
		pullRequest := row.PullRequest
		return startTarget{
			repository:   pullRequest.Repository.FullName(),
			checkout:     row.Checkout,
			sessionName:  pullRequestSessionName(pullRequest),
			subject:      url,
			introduction: "for " + url,
			cooldownKey:  url,
			result:       map[string]any{"pull_request": url},
			worksOn:      func(session Session) bool { return worksOnPullRequest(session, pullRequest) },
		}, nil
	}
	return startTarget{}, fmt.Errorf("%s is not on the pull request board", url)
}

func documentTarget(call plugin.ToolCall, repository, file string) (startTarget, error) {
	for _, toolRow := range call.Rows(agentplans.BoardName) {
		row := toolRow.Row.(agentplans.Row)
		if !strings.EqualFold(row.Repository, repository) || row.Doc.File != file {
			continue
		}
		subject := row.Location + " in " + repository
		return startTarget{
			repository:   repository,
			checkout:     row.Checkout,
			sessionName:  path.Base(repository) + "-" + strings.TrimSuffix(filepath.Base(file), ".md"),
			subject:      subject,
			introduction: "for " + subject,
			cooldownKey:  repository + "/" + file,
			result:       map[string]any{"repository": repository, "file": file},
			worksOn:      func(session Session) bool { return worksOnDocument(session, row) },
		}, nil
	}
	return startTarget{}, fmt.Errorf("%s in %s is not on the agent plans board", file, repository)
}

func checkoutOfRepository(call plugin.ToolCall, repository string) (string, error) {
	known := map[string]bool{}
	var matched []string
	checkouts := map[string]string{}
	consider := func(fullName, shortName, checkout string) {
		known[shortName] = true
		if !strings.EqualFold(fullName, repository) && !strings.EqualFold(shortName, repository) {
			return
		}
		key := strings.ToLower(fullName)
		if _, seen := checkouts[key]; !seen {
			matched = append(matched, fullName)
			checkouts[key] = checkout
		}
	}
	for _, toolRow := range call.Rows(pullrequests.BoardName) {
		row := toolRow.Row.(pullrequests.Row)
		consider(row.PullRequest.Repository.FullName(), row.PullRequest.Repository.Name, row.Checkout)
	}
	heldByPullRequests := len(matched) > 0
	planCheckout := ""
	for _, toolRow := range call.Rows(agentplans.BoardName) {
		row := toolRow.Row.(agentplans.Row)
		if strings.Contains(row.Repository, "/") {
			consider(row.Repository, path.Base(row.Repository), row.Checkout)
			continue
		}
		known[row.Repository] = true
		if planCheckout == "" && strings.EqualFold(row.Repository, repository) {
			planCheckout = row.Checkout
		}
	}
	for _, toolRow := range call.Rows(requests.BoardName) {
		row := toolRow.Row.(requests.Row)
		consider(row.Request.Repository, path.Base(row.Request.Repository), row.Checkout)
	}
	distinct := map[string]bool{}
	for _, checkout := range checkouts {
		distinct[checkout] = true
	}
	switch {
	case len(distinct) > 1:
		slices.Sort(matched)
		return "", fmt.Errorf("more than one repository is named %s; say which: %s", repository, strings.Join(matched, ", "))
	case !heldByPullRequests && planCheckout != "":
		return planCheckout, nil
	case len(matched) > 0 && checkouts[strings.ToLower(matched[0])] == "":
		return "", plugin.NoClone(matched[0])
	case len(matched) > 0:
		return checkouts[strings.ToLower(matched[0])], nil
	}
	names := slices.Sorted(maps.Keys(known))
	return "", fmt.Errorf("no board has the repository %s; the repositories on the boards are %s", repository, strings.Join(names, ", "))
}

func (starter *sessionStarter) repositoryTarget(call plugin.ToolCall, repository, prompt string) (startTarget, error) {
	checkout, err := checkoutOfRepository(call, repository)
	if err != nil {
		return startTarget{}, err
	}
	return startTarget{
		repository:   repository,
		checkout:     checkout,
		sessionName:  path.Base(repository) + "-" + starter.now().Format("0102-1504"),
		subject:      repository,
		introduction: "in " + repository,
		cooldownKey:  repository + "\n" + prompt,
		result:       map[string]any{"repository": repository},
	}, nil
}

func (starter *sessionStarter) member(providerName string) (namedProvider, bool) {
	for _, member := range starter.provider.members {
		if member.name == providerName || providerName == "" {
			return member, true
		}
	}
	return namedProvider{}, false
}

func (starter *sessionStarter) startingMember(providerName string) (namedProvider, error) {
	var starting []string
	for _, member := range starter.provider.members {
		if !canStartSessions(member.provider) {
			continue
		}
		if providerName == "" || member.name == providerName {
			return member, nil
		}
		starting = append(starting, member.name)
	}
	if providerName == "" {
		return namedProvider{}, errors.New("no provider in [agent_sessions] providers can start sessions")
	}
	return namedProvider{}, fmt.Errorf("provider %q is not one that can start sessions; the ones that can are %s", providerName, strings.Join(starting, ", "))
}

func (starter *sessionStarter) startCommand(providerName, sessionName, prompt string) []string {
	member, found := starter.member(providerName)
	if !found {
		return nil
	}
	return member.provider.StartCommand(sessionName, prompt)
}

func (starter *sessionStarter) asksForAnswers(providerName string) bool {
	member, found := starter.member(providerName)
	return found && starter.provider.asksForAnswers(member)
}

func (starter *sessionStarter) claim(key string) (recentStart time.Time, recent bool) {
	starter.mutex.Lock()
	defer starter.mutex.Unlock()
	now := starter.now()
	if startedAt, started := starter.startedAt[key]; started && now.Sub(startedAt) < startCooldown {
		return startedAt, true
	}
	starter.startedAt[key] = now
	return time.Time{}, false
}

func (starter *sessionStarter) release(key string) {
	starter.mutex.Lock()
	defer starter.mutex.Unlock()
	delete(starter.startedAt, key)
}

func (starter *sessionStarter) start(target startTarget, prompt string) (any, error) {
	if target.worksOn != nil {
		sessions, err := starter.provider.Sessions()
		if err != nil {
			return nil, err
		}
		for _, session := range sessions {
			if target.worksOn(session) {
				return nil, fmt.Errorf("session %s (%s) already works on %s; use message_session with its id; no session was started", session.ID, session.Name, target.subject)
			}
		}
	}
	if target.checkout == "" && target.repository == "" {
		return nil, fmt.Errorf("the directory of %s is not known; no session was started", target.subject)
	}
	if target.checkout == "" {
		return nil, fmt.Errorf("%w; no session was started", plugin.NoClone(target.repository))
	}
	if info, err := os.Stat(target.checkout); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("the checkout %s does not exist; no session was started", target.checkout)
	}
	if target.details != "" {
		prompt += "\n\n" + target.details
	}
	fullPrompt := fmt.Sprintf("%s\n\nThis session was started by opr %s.", prompt, target.introduction)
	if starter.asksForAnswers(target.provider) {
		fullPrompt += " " + starter.provider.answerLine(target.sessionName)
	}
	fullPrompt = strings.ReplaceAll(fullPrompt, "\x00", "")
	commandLine := make([]string, 0, len(starter.windowCommand)+4)
	for _, argument := range starter.windowCommand {
		commandLine = append(commandLine, strings.ReplaceAll(argument, "{directory}", target.checkout))
	}
	commandLine = append(commandLine, starter.startCommand(target.provider, target.sessionName, fullPrompt)...)
	if _, err := shell.Run(commandLine...); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("window_command did not return within %s; it must return once the window is open", shell.CommandTimeout)
		}
		return nil, fmt.Errorf("opening the window: %w", err)
	}
	starter.provider.record(plugin.Event{
		Board: pluginName, Kind: EventSessionStarted, Actor: actorOf(target.byAgent),
		Summary: "started " + target.sessionName + " " + target.introduction, Detail: prompt,
	})
	result := maps.Clone(target.result)
	result["session_name"] = target.sessionName
	result["started"] = true
	return result, nil
}
