package codex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/operator"
)

type fakeShell struct {
	commands [][]string
	inputs   []string
	cache    string
	outcomes []outcome
}

type outcome struct {
	output string
	err    error
}

const stream = `{"type":"thread.started","thread_id":"01a29524-aaaa"}
{"type":"turn.started"}
not json at all
{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"I'll call the tools."}}
{"type":"item.started","item":{"id":"item_1","type":"mcp_tool_call","server":"opr","tool":"list_pull_requests","arguments":{},"result":null,"error":null,"status":"in_progress"}}
{"type":"item.completed","item":{"id":"item_1","type":"mcp_tool_call","server":"opr","tool":"list_pull_requests","arguments":{},"result":{"content":[{"type":"text","text":"[...]"}],"structured_content":null},"error":null,"status":"completed"}}
{"type":"item.started","item":{"id":"item_2","type":"mcp_tool_call","server":"opr","tool":"enable_auto_merge","arguments":{"url": "https://github.com/acme/storefront/pull/1"},"result":null,"error":null,"status":"in_progress"}}
{"type":"item.completed","item":{"id":"item_2","type":"mcp_tool_call","server":"opr","tool":"enable_auto_merge","arguments":{"url": "https://github.com/acme/storefront/pull/1"},"result":null,"error":{"message":"refused"},"status":"failed"}}
{"type":"item.completed","item":{"id":"item_3","type":"agent_message","text":"Nothing to do"}}
{"type":"turn.completed","usage":{"input_tokens":51954,"cached_input_tokens":40000,"cache_write_input_tokens":1000,"output_tokens":101,"reasoning_output_tokens":12}}
`

func installFakeShell(t *testing.T, outcomes ...outcome) *fakeShell {
	t.Helper()
	fake := &fakeShell{outcomes: outcomes, cache: t.TempDir()}
	originalRun, originalCache := shell.RunInWithInputContext, cacheDirectory
	t.Cleanup(func() { shell.RunInWithInputContext, cacheDirectory = originalRun, originalCache })
	cacheDirectory = func() (string, error) { return fake.cache, nil }
	shell.RunInWithInputContext = func(_ context.Context, _, input string, arguments ...string) ([]byte, error) {
		fake.inputs = append(fake.inputs, input)
		fake.commands = append(fake.commands, arguments)
		if len(fake.outcomes) == 0 {
			return []byte(stream), nil
		}
		next := fake.outcomes[0]
		fake.outcomes = fake.outcomes[1:]
		return []byte(next.output), next.err
	}
	return fake
}

func newProvider(t *testing.T) *provider {
	t.Helper()
	return newProviderSavingTo(filepath.Join(t.TempDir(), "operator-provider.json"))
}

func newProviderSavingTo(statePath string) *provider {
	return newCodexProvider(operator.ProviderSettings{
		Model: "gpt-5", Instructions: func() (string, error) { return "Watch the pull requests.", nil },
		ToolServerURL: "http://127.0.0.1:7341/mcp", StatePath: statePath,
	})
}

func TestFirstWakeStartsAThreadAndLaterOnesResumeItWithoutStandardInput(t *testing.T) {
	fake := installFakeShell(t)
	provider := newProvider(t)

	_, firstErr := provider.Wake(context.Background(), "first prompt")
	_, secondErr := provider.Wake(context.Background(), "second prompt")

	if firstErr != nil || secondErr != nil {
		t.Fatalf("errors = %v and %v", firstErr, secondErr)
	}
	flags := []string{
		"--json", "--ignore-user-config", "--skip-git-repo-check", "-m", "gpt-5", "-c", `sandbox_mode="read-only"`,
		"-c", `mcp_servers.opr.url="http://127.0.0.1:7341/mcp"`, "-c", `developer_instructions="Watch the pull requests."`,
	}
	first := append(append([]string{"codex", "exec"}, flags...), "first prompt")
	second := append(append([]string{"codex", "exec", "resume", "01a29524-aaaa"}, flags...), "second prompt")
	if len(fake.commands) != 2 || !slices.Equal(fake.commands[0], first) || !slices.Equal(fake.commands[1], second) {
		t.Fatalf("commands = %q", fake.commands)
	}
	if fake.inputs[0] != "" || fake.inputs[1] != "" {
		t.Fatalf("standard input = %q", fake.inputs)
	}
}

func TestWakePassesTheModelAndEffortOnlyWhenTheyAreSet(t *testing.T) {
	fake := installFakeShell(t)
	without, with := newProvider(t), newProvider(t)
	without.settings.Model = ""
	with.settings.Effort = "xhigh"

	without.Wake(context.Background(), "prompt")
	with.Wake(context.Background(), "prompt")

	if slices.Contains(fake.commands[0], "-m") || strings.Contains(strings.Join(fake.commands[0], " "), "model_reasoning_effort") {
		t.Fatalf("command = %q", fake.commands[0])
	}
	if !strings.Contains(strings.Join(fake.commands[1], " "), `-m gpt-5 -c model_reasoning_effort="xhigh" -c sandbox_mode`) {
		t.Fatalf("command = %q", fake.commands[1])
	}
}

func TestWakeAsksForTheInstructionsOnEveryTurnAndFailsWhenTheyCannotBeRead(t *testing.T) {
	fake := installFakeShell(t)
	provider := newProvider(t)
	text, failure := "first instructions", error(nil)
	provider.settings.Instructions = func() (string, error) { return text, failure }

	_, firstErr := provider.Wake(context.Background(), "first")
	text = "edited instructions"
	_, secondErr := provider.Wake(context.Background(), "second")
	failure = errors.New("instructions_file cannot be read")
	_, thirdErr := provider.Wake(context.Background(), "third")

	if firstErr != nil || secondErr != nil || thirdErr == nil || !strings.Contains(thirdErr.Error(), "cannot be read") {
		t.Fatalf("errors = %v, %v, %v", firstErr, secondErr, thirdErr)
	}
	if len(fake.commands) != 2 || !strings.Contains(strings.Join(fake.commands[0], " "), `developer_instructions="first instructions"`) ||
		!strings.Contains(strings.Join(fake.commands[1], " "), `developer_instructions="edited instructions"`) {
		t.Fatalf("commands = %q", fake.commands)
	}
}

func TestWakeReturnsTheLastMessageTheToolCallsAndWhatTheTurnUsed(t *testing.T) {
	installFakeShell(t)

	reply, err := newProvider(t).Wake(context.Background(), "prompt")

	expected := []operator.ToolUse{
		{Name: "list_pull_requests"},
		{Name: "enable_auto_merge", Input: `{"url":"https://github.com/acme/storefront/pull/1"}`, Failed: true},
	}
	if err != nil || reply.Text != "Nothing to do" || !slices.Equal(reply.ToolUses, expected) {
		t.Fatalf("reply = %+v, error = %v, expected tool uses %+v", reply, err, expected)
	}
	used := operator.Usage{InputTokens: 10954, CacheReadTokens: 40000, CacheWriteTokens: 1000, OutputTokens: 101}
	if reply.Usage != used || reply.Provider != "codex" || reply.Model != "gpt-5" || reply.ConversationID != "01a29524-aaaa" {
		t.Fatalf("reply = %+v, expected usage %+v", reply, used)
	}
}

func TestWakeFailsWhenTheStreamHasNoMessage(t *testing.T) {
	installFakeShell(t, outcome{output: "{\"type\":\"thread.started\",\"thread_id\":\"t1\"}\n{\"type\":\"turn.completed\"}"})

	_, err := newProvider(t).Wake(context.Background(), "prompt")

	if err == nil || !strings.Contains(err.Error(), "codex printed no reply: ") || !strings.Contains(err.Error(), "thread.started") {
		t.Fatalf("error = %v", err)
	}
}

func TestWakeAfterARestartResumesTheThreadStartedBeforeIt(t *testing.T) {
	fake := installFakeShell(t)
	statePath := filepath.Join(t.TempDir(), "operator-provider.json")
	newProviderSavingTo(statePath).Wake(context.Background(), "before the restart")

	newProviderSavingTo(statePath).Wake(context.Background(), "after the restart")

	if len(fake.commands) != 2 || fake.commands[1][2] != "resume" || fake.commands[1][3] != "01a29524-aaaa" {
		t.Fatalf("commands = %q", fake.commands)
	}
}

func TestWakeStartsANewThreadAndSavesItWhenResumingFindsNone(t *testing.T) {
	newStream := strings.ReplaceAll(stream, "01a29524-aaaa", "01b00000-bbbb")
	fake := installFakeShell(t, outcome{output: stream}, outcome{err: errors.New("thread/resume failed: no rollout found for thread id 01a29524-aaaa")}, outcome{output: newStream}, outcome{output: newStream})
	statePath := filepath.Join(t.TempDir(), "operator-provider.json")
	provider := newProviderSavingTo(statePath)

	provider.Wake(context.Background(), "first")
	reply, err := provider.Wake(context.Background(), "second")
	newProviderSavingTo(statePath).Wake(context.Background(), "third, after a restart")

	if err != nil || reply.Text != "Nothing to do" {
		t.Fatalf("reply = %q, error = %v", reply.Text, err)
	}
	if len(fake.commands) != 4 || fake.commands[2][2] != "--json" || fake.commands[2][len(fake.commands[2])-1] != "second" ||
		fake.commands[3][2] != "resume" || fake.commands[3][3] != "01b00000-bbbb" {
		t.Fatalf("commands = %q", fake.commands)
	}
	if _, err := os.Stat(statePath); err != nil {
		t.Fatalf("state file: %v", err)
	}
}

const sameThreadStream = `{"type":"thread.started","thread_id":"01c00000-cccc"}
{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"Nothing to do"}}
`

func TestWakeThatFailsAfterStartingAThreadKeepsItForTheNextWakeAndAfterARestart(t *testing.T) {
	fake := installFakeShell(t, outcome{output: `{"type":"thread.started","thread_id":"01c00000-cccc"}
{"type":"turn.failed","error":{"message":"model overloaded"}}
`, err: errors.New("model overloaded")}, outcome{output: sameThreadStream}, outcome{output: sameThreadStream})
	statePath := filepath.Join(t.TempDir(), "operator-provider.json")
	provider := newProviderSavingTo(statePath)

	_, firstErr := provider.Wake(context.Background(), "first")
	provider.Wake(context.Background(), "second, by the same provider")
	newProviderSavingTo(statePath).Wake(context.Background(), "third, after a restart")

	if firstErr == nil || firstErr.Error() != "model overloaded" {
		t.Fatalf("error = %v", firstErr)
	}
	for _, command := range fake.commands[1:] {
		if command[2] != "resume" || command[3] != "01c00000-cccc" {
			t.Fatalf("command = %q", command)
		}
	}
}

func writeRollout(t *testing.T, threadID string, lines ...string) {
	t.Helper()
	home := t.TempDir()
	original := codexHome
	t.Cleanup(func() { codexHome = original })
	codexHome = func() string { return home }
	directory := filepath.Join(home, "sessions", "2026", "12", "20")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "rollout-2026-12-20T09-00-00-"+threadID+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func tokenCount(primaryUsed float64, primaryResets int64, secondaryUsed float64, secondaryResets int64) string {
	return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":%v,"window_minutes":300,"resets_at":%d},"secondary":{"used_percent":%v,"window_minutes":10080,"resets_at":%d}}}}`,
		primaryUsed, primaryResets, secondaryUsed, secondaryResets)
}

const limitedStream = `{"type":"thread.started","thread_id":"01d00000-dddd"}
{"type":"turn.started"}
{"type":"error","message":"You've hit your usage limit. Try again at 5:53 PM."}
{"type":"turn.failed","error":{"message":"You've hit your usage limit. Try again at 5:53 PM.","code":"usage_limit_reached"}}
`

func TestWakeThatHitsTheUsageLimitLeavesTheResetEmptyWhenThereIsNoRollout(t *testing.T) {
	installFakeShell(t, outcome{output: limitedStream})
	home := t.TempDir()
	original := codexHome
	t.Cleanup(func() { codexHome = original })
	codexHome = func() string { return home }

	_, err := newProvider(t).Wake(context.Background(), "prompt")

	var limit *operator.UsageLimitError
	if !errors.As(err, &limit) || !limit.ResetsAt.IsZero() {
		t.Fatalf("error = %#v", err)
	}
}

func TestWakeFailsWithTheMessageOfAFailedTurnOrWhatCodexSaidWhenItExitsWithAnError(t *testing.T) {
	cases := map[string]outcome{
		"The model is overloaded.": {output: `{"type":"thread.started","thread_id":"t1"}
{"type":"turn.started"}
{"type":"error","message":"The model is overloaded."}
{"type":"turn.failed","error":{"message":"The model is overloaded."}}
`},
		"Not logged in": {err: errors.New("Not logged in")},
	}
	for expected, failure := range cases {
		installFakeShell(t, failure)

		_, err := newProvider(t).Wake(context.Background(), "prompt")

		if err == nil || err.Error() != expected {
			t.Fatalf("error = %v, expected %q", err, expected)
		}
	}
}

func TestWakeThatHitsTheUsageLimitFailsWithTheResetOfTheFullWindowOrTheLaterOneFromTheRollout(t *testing.T) {
	earlier, fullReset, laterButNotFull := int64(1798000000), int64(1798100000), int64(1798900000)
	cases := map[string]struct {
		lines    []string
		expected int64
	}{
		"a full window wins over a later one": {
			lines: []string{
				tokenCount(10, earlier, 20, earlier),
				tokenCount(100, fullReset, 40, laterButNotFull),
				`{"type":"event_msg","payload":{"type":"agent_message"}}`,
			},
			expected: fullReset,
		},
		"the later reset wins when no window is full": {
			lines:    []string{tokenCount(60, fullReset, 40, laterButNotFull)},
			expected: laterButNotFull,
		},
	}
	for name, test := range cases {
		installFakeShell(t, outcome{output: limitedStream, err: errors.New("exit status 1")})
		writeRollout(t, "01d00000-dddd", test.lines...)

		_, err := newProvider(t).Wake(context.Background(), "prompt")

		var limit *operator.UsageLimitError
		if !errors.As(err, &limit) || limit.Provider != "codex" || !limit.ResetsAt.Equal(time.Unix(test.expected, 0)) {
			t.Fatalf("%s: error = %#v", name, err)
		}
	}
}

func TestWakeThatStartsFreshNeitherResumesNorSavesAConversation(t *testing.T) {
	fake := installFakeShell(t)
	statePath := filepath.Join(t.TempDir(), "operator-provider.json")
	newProviderSavingTo(statePath).Wake(context.Background(), "a turn that continues")
	saved := savedThreadID(statePath)
	settings := newProviderSavingTo(statePath).settings
	settings.StartFresh = true
	fresh := newCodexProvider(settings)

	first, firstErr := fresh.Wake(context.Background(), "first prompt")
	_, secondErr := fresh.Wake(context.Background(), "second prompt")

	if firstErr != nil || secondErr != nil || first.ConversationID == "" {
		t.Fatalf("reply = %+v, errors = %v and %v", first, firstErr, secondErr)
	}
	for _, command := range fake.commands[1:] {
		if slices.Contains(command, "resume") {
			t.Fatalf("command = %q", command)
		}
	}
	if got := savedThreadID(statePath); got != saved {
		t.Fatalf("saved conversation = %q, expected it left as %q", got, saved)
	}
}
