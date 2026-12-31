package claude

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/internal/ui"
	"github.com/ghmeier/operator/plugins/operator"
)

func init() {
	operator.RegisterProvider("claude", func(settings operator.ProviderSettings) (operator.Provider, error) {
		return newClaudeProvider(settings), nil
	})
}

func newClaudeProvider(settings operator.ProviderSettings) *provider {
	made := &provider{settings: settings}
	if !settings.StartFresh {
		made.sessionID = savedSessionID(settings.StatePath)
	}
	return made
}

const defaultModel = "sonnet"

var cacheDirectory = os.UserCacheDir

var newSessionID = func() string {
	var bytes [16]byte
	_, _ = rand.Read(bytes[:])
	bytes[6] = bytes[6]&0x0f | 0x40
	bytes[8] = bytes[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", bytes[0:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:])
}

type provider struct {
	settings operator.ProviderSettings

	mutex     sync.Mutex
	sessionID string
}

func (provider *provider) Wake(ctx context.Context, prompt string) (operator.Reply, error) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	if !provider.settings.StartFresh && provider.sessionID != "" {
		reply, err := provider.run(ctx, prompt, "--resume")
		// claude reports "no conversation found" when it never saved the session.
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "no conversation found") {
			return reply, err
		}
	}
	provider.sessionID = newSessionID()
	if !provider.settings.StartFresh {
		_ = plugin.WriteStateFile(provider.settings.StatePath, sessionDocument{SessionID: provider.sessionID})
	}
	return provider.run(ctx, prompt, "--session-id")
}

type sessionDocument struct {
	SessionID string `json:"session_id"`
}

func savedSessionID(path string) string {
	text, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var document sessionDocument
	if json.Unmarshal(text, &document) != nil {
		return ""
	}
	return document.SessionID
}

// claude looks a conversation up by its working directory, so every turn runs in the same one.
func workingDirectory() (string, error) {
	cache, err := cacheDirectory()
	if err != nil {
		return "", fmt.Errorf("finding a directory for the operator agent to run in: %w", err)
	}
	directory := filepath.Join(cache, "opr", "operator")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return "", fmt.Errorf("making the operator agent's directory: %w", err)
	}
	return directory, nil
}

// run passes the prompt on standard input, because the lists that --tools and --allowed-tools
// take would swallow it as an argument; those flags use the = form for the same reason.
func (provider *provider) run(ctx context.Context, prompt, sessionFlag string) (operator.Reply, error) {
	directory, err := workingDirectory()
	if err != nil {
		return operator.Reply{}, err
	}
	instructions, err := provider.settings.Instructions()
	if err != nil {
		return operator.Reply{}, err
	}
	servers, err := json.Marshal(map[string]any{
		"mcpServers": map[string]any{"opr": map[string]string{"type": "http", "url": provider.settings.ToolServerURL}},
	})
	if err != nil {
		return operator.Reply{}, err
	}
	arguments := []string{"claude", "-p", sessionFlag, provider.sessionID, "--model", cmp.Or(provider.settings.Model, defaultModel)}
	if provider.settings.Effort != "" {
		arguments = append(arguments, "--effort", provider.settings.Effort)
	}
	arguments = append(arguments,
		"--setting-sources=project", "--strict-mcp-config", "--mcp-config="+string(servers), "--allowed-tools=mcp__opr", "--disallowed-tools=mcp__opr__reply", "--tools=",
		"--output-format", "stream-json", "--verbose", "--append-system-prompt", instructions, "--name", "opr-operator")
	output, err := shell.RunInWithInputContext(ctx, directory, prompt, arguments...)
	reply, parseErr := parseStream(output)
	reply.Provider, reply.ConversationID = "claude", provider.sessionID
	reply.Model = cmp.Or(reply.Model, provider.settings.Model, defaultModel)
	if err != nil {
		var limit *operator.UsageLimitError
		if errors.As(parseErr, &limit) {
			return reply, limit
		}
		if isUsageLimit(err.Error()) {
			return reply, &operator.UsageLimitError{Provider: "claude"}
		}
		return reply, err
	}
	return reply, parseErr
}

const toolPrefix = "mcp__opr__"

type streamLine struct {
	Type          string `json:"type"`
	IsError       bool   `json:"is_error"`
	Result        string `json:"result"`
	RateLimitInfo struct {
		Status   string `json:"status"`
		ResetsAt int64  `json:"resetsAt"`
	} `json:"rate_limit_info"`
	Model   string      `json:"model"`
	Usage   streamUsage `json:"usage"`
	Message struct {
		ID    string      `json:"id"`
		Model string      `json:"model"`
		Usage streamUsage `json:"usage"`
		// Content is a list of blocks, or a plain string in a message that the user side sent.
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type streamUsage struct {
	InputTokens         int `json:"input_tokens"`
	CacheReadTokens     int `json:"cache_read_input_tokens"`
	CacheCreationTokens int `json:"cache_creation_input_tokens"`
	OutputTokens        int `json:"output_tokens"`
}

func (usage streamUsage) neutral(modelCalls int) operator.Usage {
	return operator.Usage{
		InputTokens: usage.InputTokens, CacheReadTokens: usage.CacheReadTokens,
		CacheWriteTokens: usage.CacheCreationTokens, OutputTokens: usage.OutputTokens, ModelCalls: modelCalls,
	}
}

func totalUsage(calls map[string]streamUsage) operator.Usage {
	var total streamUsage
	for _, call := range calls {
		total.InputTokens += call.InputTokens
		total.CacheReadTokens += call.CacheReadTokens
		total.CacheCreationTokens += call.CacheCreationTokens
		total.OutputTokens += call.OutputTokens
	}
	return total.neutral(len(calls))
}

type contentBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
}

func parseStream(output []byte) (operator.Reply, error) {
	var reply operator.Reply
	// A failure arrives on a later line than its call, so remember where each call went.
	positions := map[string]int{}
	var rejectedResetsAt time.Time
	// Claude Code prints one assistant line per content block, each repeating its message's id and usage.
	calls := map[string]streamUsage{}
	for text := range strings.SplitSeq(string(output), "\n") {
		var line streamLine
		if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &line); err != nil {
			continue
		}
		switch line.Type {
		case "system":
			reply.Model = cmp.Or(reply.Model, line.Model)
		case "assistant", "user":
			// A message Claude Code wrote itself, such as a notice of an error, is marked <synthetic>.
			if line.Message.ID != "" && line.Message.Model != "<synthetic>" {
				calls[line.Message.ID] = line.Message.Usage
				reply.Usage = totalUsage(calls)
				reply.Model = cmp.Or(line.Message.Model, reply.Model)
			}
			var blocks []contentBlock
			if err := json.Unmarshal(line.Message.Content, &blocks); err != nil {
				continue
			}
			for _, block := range blocks {
				switch {
				case block.Type == "tool_use":
					positions[block.ID] = len(reply.ToolUses)
					reply.ToolUses = append(reply.ToolUses, operator.ToolUse{
						Name: strings.TrimPrefix(block.Name, toolPrefix), Input: operator.CompactInput(block.Input),
					})
				case block.Type == "tool_result" && block.IsError:
					if position, found := positions[block.ToolUseID]; found {
						reply.ToolUses[position].Failed = true
					}
				}
			}
		// Claude Code reports the window a request was refused by in rate_limit_info, with resetsAt in Unix seconds.
		case "rate_limit_event":
			if line.RateLimitInfo.Status == "rejected" && line.RateLimitInfo.ResetsAt > 0 {
				rejectedResetsAt = time.Unix(line.RateLimitInfo.ResetsAt, 0)
			}
		case "result":
			if line.Usage != (streamUsage{}) {
				reply.Usage = line.Usage.neutral(len(calls))
			}
			if line.IsError {
				if isUsageLimit(line.Result) {
					return reply, &operator.UsageLimitError{Provider: "claude", ResetsAt: rejectedResetsAt}
				}
				if line.Result == "" {
					return reply, errors.New("claude reported an error without saying what it was")
				}
				return reply, errors.New(line.Result)
			}
			reply.Text = line.Result
			return reply, nil
		}
	}
	first := ui.FirstLineOfText(string(output))
	if first == "" {
		return reply, errors.New("claude printed no result")
	}
	return reply, fmt.Errorf("claude printed no result: %s", first)
}

var usageLimitPhrases = []string{"usage limit", "limit reached", "hit your limit"}

func isUsageLimit(text string) bool {
	text = strings.ToLower(text)
	return slices.ContainsFunc(usageLimitPhrases, func(phrase string) bool { return strings.Contains(text, phrase) })
}
