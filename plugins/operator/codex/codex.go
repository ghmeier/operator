package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/internal/ui"
	"github.com/ghmeier/operator/plugins/operator"
)

var efforts = []string{"low", "medium", "high", "xhigh", "max"}

func init() {
	operator.RegisterProvider("codex", buildProvider)
}

func buildProvider(settings operator.ProviderSettings) (operator.Provider, error) {
	if settings.Effort != "" && !slices.Contains(efforts, settings.Effort) {
		return nil, fmt.Errorf("[operator] effort must be one of %s for the codex provider, not %q", strings.Join(efforts, ", "), settings.Effort)
	}
	return newCodexProvider(settings), nil
}

func newCodexProvider(settings operator.ProviderSettings) *provider {
	return &provider{settings: settings, threadID: savedThreadID(settings.StatePath)}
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

// codex exec reads stdin when it has any, so the prompt is an argument; exec resume has no --sandbox flag, so -c sets the sandbox on both.
func (provider *provider) run(ctx context.Context, prompt string, resume ...string) (operator.Reply, error) {
	directory, err := workingDirectory()
	if err != nil {
		return operator.Reply{}, err
	}
	instructions, err := provider.settings.Instructions()
	if err != nil {
		return operator.Reply{}, err
	}
	arguments := append([]string{"codex", "exec"}, resume...)
	arguments = append(arguments, "--json", "--ignore-user-config", "--skip-git-repo-check")
	if provider.settings.Model != "" {
		arguments = append(arguments, "-m", provider.settings.Model)
	}
	if provider.settings.Effort != "" {
		arguments = append(arguments, "-c", "model_reasoning_effort="+strconv.Quote(provider.settings.Effort))
	}
	arguments = append(arguments,
		"-c", `sandbox_mode="read-only"`,
		"-c", "mcp_servers.opr.url="+strconv.Quote(provider.settings.ToolServerURL),
		"-c", "developer_instructions="+strconv.Quote(instructions),
		prompt)
	output, err := shell.RunInWithInputContext(ctx, directory, "", arguments...)
	if err != nil {
		return operator.Reply{}, err
	}
	reply, threadID, err := parseStream(output)
	if threadID != "" && threadID != provider.threadID {
		provider.threadID = threadID
		_ = plugin.WriteStateFile(provider.settings.StatePath, threadDocument{ThreadID: threadID})
	}
	return reply, err
}

type streamLine struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"`
	Error    struct {
		Message string `json:"message"`
	} `json:"error"`
	Item struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
		Error     json.RawMessage `json:"error"`
		Status    string          `json:"status"`
	} `json:"item"`
}

func parseStream(output []byte) (operator.Reply, string, error) {
	var reply operator.Reply
	var threadID, text, streamError string
	var turnFailure *string
	for _, raw := range strings.Split(string(output), "\n") {
		var line streamLine
		if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &line); err != nil {
			continue
		}
		switch line.Type {
		case "thread.started":
			threadID = line.ThreadID
		case "error":
			streamError = line.Message
		case "turn.failed":
			message := line.Error.Message
			turnFailure = &message
		case "item.completed":
			switch line.Item.Type {
			case "agent_message":
				text = line.Item.Text
			case "mcp_tool_call":
				failed := line.Item.Status != "completed" || (len(line.Item.Error) > 0 && string(line.Item.Error) != "null")
				reply.ToolUses = append(reply.ToolUses, operator.ToolUse{
					Name: line.Item.Tool, Input: compactInput(line.Item.Arguments), Failed: failed,
				})
			}
		}
	}
	if turnFailure != nil {
		message := *turnFailure
		if message == "" {
			message = streamError
		}
		if message == "" {
			message = "codex reported a failed turn without saying why"
		}
		return operator.Reply{}, threadID, errors.New(message)
	}
	if text == "" {
		first := ui.FirstLineOfText(string(output))
		if first == "" {
			return operator.Reply{}, threadID, errors.New("codex printed no reply")
		}
		return operator.Reply{}, threadID, fmt.Errorf("codex printed no reply: %s", first)
	}
	reply.Text = text
	return reply, threadID, nil
}

func compactInput(input json.RawMessage) string {
	var compact bytes.Buffer
	if err := json.Compact(&compact, input); err != nil {
		return ""
	}
	if text := compact.String(); text != "{}" && text != "null" {
		return text
	}
	return ""
}
