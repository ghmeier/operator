package codex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
{"type":"turn.completed","usage":{"input_tokens":51954,"output_tokens":101}}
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

func TestWakeReturnsTheLastMessageAndTheToolCallsWithTheFailedOneMarked(t *testing.T) {
	installFakeShell(t)

	reply, err := newProvider(t).Wake(context.Background(), "prompt")

	expected := []operator.ToolUse{
		{Name: "list_pull_requests"},
		{Name: "enable_auto_merge", Input: `{"url":"https://github.com/acme/storefront/pull/1"}`, Failed: true},
	}
	if err != nil || reply.Text != "Nothing to do" || !slices.Equal(reply.ToolUses, expected) {
		t.Fatalf("reply = %+v, error = %v, expected tool uses %+v", reply, err, expected)
	}
}

func TestWakeFailsWithTheMessageOfAFailedTurn(t *testing.T) {
	installFakeShell(t, outcome{output: `{"type":"thread.started","thread_id":"t1"}
{"type":"turn.started"}
{"type":"error","message":"You've hit your usage limit."}
{"type":"turn.failed","error":{"message":"You've hit your usage limit."}}
`})

	_, err := newProvider(t).Wake(context.Background(), "prompt")

	if err == nil || err.Error() != "You've hit your usage limit." {
		t.Fatalf("error = %v", err)
	}
}

func TestWakeFailsWithWhatCodexSaidWhenItExitsWithAnError(t *testing.T) {
	installFakeShell(t, outcome{err: errors.New("Not logged in")})

	_, err := newProvider(t).Wake(context.Background(), "prompt")

	if err == nil || err.Error() != "Not logged in" {
		t.Fatalf("error = %v", err)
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

func TestWakeThatFailsAfterStartingAThreadSavesItAndTheNextWakeResumesIt(t *testing.T) {
	fake := installFakeShell(t, outcome{output: `{"type":"thread.started","thread_id":"01c00000-cccc"}
{"type":"turn.failed","error":{"message":"usage limit"}}
`, err: errors.New("usage limit")})
	statePath := filepath.Join(t.TempDir(), "operator-provider.json")

	_, firstErr := newProviderSavingTo(statePath).Wake(context.Background(), "first")
	newProviderSavingTo(statePath).Wake(context.Background(), "second")

	if firstErr == nil || firstErr.Error() != "usage limit" {
		t.Fatalf("error = %v", firstErr)
	}
	if fake.commands[1][2] != "resume" || fake.commands[1][3] != "01c00000-cccc" {
		t.Fatalf("command = %q", fake.commands[1])
	}
}

func TestFailedTurnKeepsTheThreadForTheNextWake(t *testing.T) {
	fake := installFakeShell(t, outcome{output: stream}, outcome{err: errors.New("network unreachable")})
	provider := newProvider(t)

	provider.Wake(context.Background(), "first")
	provider.Wake(context.Background(), "second, which fails")
	provider.Wake(context.Background(), "third")

	if fake.commands[2][2] != "resume" || fake.commands[2][3] != "01a29524-aaaa" {
		t.Fatalf("command = %q", fake.commands[2])
	}
}
