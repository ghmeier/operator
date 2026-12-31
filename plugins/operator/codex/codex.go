package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/internal/ui"
	"github.com/ghmeier/operator/plugins/operator"
)

func init() {
	operator.RegisterProvider("codex", func(settings operator.ProviderSettings) (operator.Provider, error) {
		return newCodexProvider(settings), nil
	})
}

func newCodexProvider(settings operator.ProviderSettings) *provider {
	made := &provider{settings: settings}
	if !settings.StartFresh {
		made.threadID = savedThreadID(settings.StatePath)
	}
	return made
}

var cacheDirectory = os.UserCacheDir

type provider struct {
	settings operator.ProviderSettings

	mutex    sync.Mutex
	threadID string
}

func (provider *provider) Wake(ctx context.Context, prompt string) (operator.Reply, error) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	if provider.settings.StartFresh {
		provider.threadID = ""
	}
	if provider.threadID != "" {
		reply, err := provider.run(ctx, prompt, "resume", provider.threadID)
		// codex reports a missing rollout or thread when it no longer has the conversation.
		if err == nil || !threadIsGone(err) {
			return reply, err
		}
		provider.threadID = ""
	}
	return provider.run(ctx, prompt)
}

func threadIsGone(err error) bool {
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "no rollout found") || strings.Contains(text, "thread not found") || strings.Contains(text, "session not found")
}

type threadDocument struct {
	ThreadID string `json:"thread_id"`
}

func savedThreadID(path string) string {
	text, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var document threadDocument
	if json.Unmarshal(text, &document) != nil {
		return ""
	}
	return document.ThreadID
}

func workingDirectory() (string, error) {
	cache, err := cacheDirectory()
	if err != nil {
		return "", fmt.Errorf("finding a directory for the operator agent to run in: %w", err)
	}
	directory := filepath.Join(cache, "opr", "operator-codex")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return "", fmt.Errorf("making the operator agent's directory: %w", err)
	}
	return directory, nil
}

func (provider *provider) run(ctx context.Context, prompt string, resume ...string) (operator.Reply, error) {
	directory, err := workingDirectory()
	if err != nil {
		return operator.Reply{}, err
	}
	instructions, err := provider.settings.Instructions()
	if err != nil {
		return operator.Reply{}, err
	}
	output, err := shell.RunInWithInputContext(ctx, directory, "", provider.arguments(prompt, instructions, resume)...)
	reply, threadID, parseErr := parseStream(output)
	reply.Provider, reply.Model = "codex", provider.settings.Model
	if threadID != "" && threadID != provider.threadID {
		provider.threadID = threadID
		if !provider.settings.StartFresh {
			_ = plugin.WriteStateFile(provider.settings.StatePath, threadDocument{ThreadID: threadID})
		}
	}
	reply.ConversationID = provider.threadID
	if errors.Is(parseErr, errUsageLimit) || (err != nil && isUsageLimit(err.Error())) {
		return reply, &operator.UsageLimitError{Provider: "codex", ResetsAt: limitResetsAt(provider.threadID)}
	}
	if err != nil {
		return reply, err
	}
	return reply, parseErr
}

// codex exec reads standard input when it has any, so the prompt is an argument, and exec resume has
// no --sandbox flag, so -c sets the sandbox on both.
func (provider *provider) arguments(prompt, instructions string, resume []string) []string {
	arguments := append([]string{"codex", "exec"}, resume...)
	arguments = append(arguments, "--json", "--ignore-user-config", "--skip-git-repo-check")
	if provider.settings.Model != "" {
		arguments = append(arguments, "-m", provider.settings.Model)
	}
	if provider.settings.Effort != "" {
		arguments = append(arguments, "-c", "model_reasoning_effort="+strconv.Quote(provider.settings.Effort))
	}
	return append(arguments,
		"-c", `sandbox_mode="read-only"`,
		"-c", "mcp_servers.opr.url="+strconv.Quote(provider.settings.ToolServerURL),
		"-c", "developer_instructions="+strconv.Quote(instructions),
		prompt)
}

type streamLine struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"`
	Error    struct {
		Message string `json:"message"`
	} `json:"error"`
	Item  streamItem  `json:"item"`
	Usage streamUsage `json:"usage"`
}

type streamUsage struct {
	InputTokens      int `json:"input_tokens"`
	CachedTokens     int `json:"cached_input_tokens"`
	CacheWriteTokens int `json:"cache_write_input_tokens"`
	OutputTokens     int `json:"output_tokens"`
}

// codex counts the tokens it read from and wrote to the cache within input_tokens.
func (usage streamUsage) neutral() operator.Usage {
	return operator.Usage{
		InputTokens:     max(usage.InputTokens-usage.CachedTokens-usage.CacheWriteTokens, 0),
		CacheReadTokens: usage.CachedTokens, CacheWriteTokens: usage.CacheWriteTokens, OutputTokens: usage.OutputTokens,
	}
}

type streamItem struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Error     json.RawMessage `json:"error"`
	Status    string          `json:"status"`
}

func parseStream(output []byte) (operator.Reply, string, error) {
	var reply operator.Reply
	var threadID, text, streamError string
	turnFailed, failureMessage := false, ""
	for raw := range strings.SplitSeq(string(output), "\n") {
		var line streamLine
		if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &line); err != nil {
			continue
		}
		switch line.Type {
		case "thread.started":
			threadID = line.ThreadID
		case "error":
			streamError = line.Message
		case "turn.completed":
			reply.Usage = line.Usage.neutral()
		case "turn.failed":
			turnFailed, failureMessage = true, line.Error.Message
		case "item.completed":
			switch line.Item.Type {
			case "agent_message":
				text = line.Item.Text
			case "mcp_tool_call":
				reply.ToolUses = append(reply.ToolUses, toolUse(line.Item))
			}
		}
	}
	if turnFailed {
		message := cmp.Or(failureMessage, streamError, "codex reported a failed turn without saying why")
		if isUsageLimit(message) || isUsageLimit(streamError) {
			return reply, threadID, fmt.Errorf("%w: %s", errUsageLimit, message)
		}
		return reply, threadID, errors.New(message)
	}
	if isUsageLimit(streamError) && text == "" {
		return reply, threadID, fmt.Errorf("%w: %s", errUsageLimit, streamError)
	}
	if text == "" {
		first := ui.FirstLineOfText(string(output))
		if first == "" {
			return reply, threadID, errors.New("codex printed no reply")
		}
		return reply, threadID, fmt.Errorf("codex printed no reply: %s", first)
	}
	reply.Text = text
	return reply, threadID, nil
}

func toolUse(item streamItem) operator.ToolUse {
	failed := item.Status != "completed" || (len(item.Error) > 0 && string(item.Error) != "null")
	return operator.ToolUse{Name: item.Tool, Input: operator.CompactInput(item.Arguments), Failed: failed}
}
