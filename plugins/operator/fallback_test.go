package operator

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

type scriptedProvider struct {
	outcomes []error
	replies  []Reply
	prompts  []string
}

func (provider *scriptedProvider) Wake(_ context.Context, prompt string) (Reply, error) {
	provider.prompts = append(provider.prompts, prompt)
	var failure error
	if len(provider.outcomes) > 0 {
		failure, provider.outcomes = provider.outcomes[0], provider.outcomes[1:]
	}
	reply := Reply{Text: "answered"}
	if len(provider.replies) > 0 {
		reply, provider.replies = provider.replies[0], provider.replies[1:]
	}
	return reply, failure
}

type fallbackFixture struct {
	fallback *fallbackProvider
	first    *scriptedProvider
	second   *scriptedProvider
	notices  []plugin.Event
	now      time.Time
	replies  []string
}

func newFallbackFixture() *fallbackFixture {
	fixture := &fallbackFixture{
		first: &scriptedProvider{}, second: &scriptedProvider{},
		now:     time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC),
		replies: []string{"Messaged storefront-1 about the failing test."},
	}
	fixture.fallback = newFallbackProvider(
		[]namedProvider{{name: "claude", provider: fixture.first}, {name: "codex", provider: fixture.second}},
		func(events ...plugin.Event) { fixture.notices = append(fixture.notices, events...) },
	)
	fixture.fallback.now = func() time.Time { return fixture.now }
	fixture.fallback.recentReplies = func(int) []string { return fixture.replies }
	return fixture
}

func (fixture *fallbackFixture) wake(prompt string) (Reply, error) {
	return fixture.fallback.Wake(context.Background(), prompt)
}

func TestWakeHandsTheNextProviderTheLatestRepliesWhenTheFirstIsLimited(t *testing.T) {
	fixture := newFallbackFixture()
	resetsAt := fixture.now.Add(2 * time.Hour)
	fixture.wake("first wake")
	fixture.first.outcomes = []error{&UsageLimitError{Provider: "claude", ResetsAt: resetsAt}}

	_, err := fixture.wake("second wake")

	if err != nil {
		t.Fatalf("the wake failed: %v", err)
	}
	handoff := fixture.second.prompts[0]
	if !strings.HasSuffix(handoff, "\nsecond wake") || !strings.Contains(handoff, "Another agent, claude,") ||
		!strings.Contains(handoff, "claude reached its usage limit") || !strings.Contains(handoff, fixture.replies[0]) {
		t.Fatalf("prompt to the second provider = %q", handoff)
	}
	if len(fixture.notices) != 1 || !strings.HasPrefix(fixture.notices[0].Summary, "claude reached its usage limit until ") ||
		!strings.HasSuffix(fixture.notices[0].Summary, "; codex is answering") {
		t.Fatalf("notices = %+v", fixture.notices)
	}
}

func TestWakeTellsTheNextProviderWhatTheLimitedOneDidAndKeepsItInTheReply(t *testing.T) {
	for name, outcome := range map[string]error{"the next answers": nil, "every provider is limited": &UsageLimitError{Provider: "codex"}} {
		t.Run(name, func(t *testing.T) {
			fixture := newFallbackFixture()
			fixture.fallback.readOnly = func(tool string) bool { return tool == readOnlyToolUse.Name }
			fixture.first.replies = []Reply{{ToolUses: []ToolUse{actingToolUse, readOnlyToolUse}, Usage: Usage{OutputTokens: 70}}}
			fixture.first.outcomes = []error{&UsageLimitError{Provider: "claude"}}
			fixture.second.replies = []Reply{{ToolUses: []ToolUse{{Name: "add_todo"}}, Usage: Usage{OutputTokens: 5}}}
			fixture.second.outcomes = []error{outcome}

			reply, err := fixture.wake("wake")

			prompt := fixture.second.prompts[0]
			if !strings.Contains(prompt, actingToolUse.Input) || strings.Contains(prompt, readOnlyToolUse.Name) {
				t.Fatalf("prompt to the second provider = %q", prompt)
			}
			if len(reply.ToolUses) != 3 || reply.Usage.OutputTokens != 75 {
				t.Fatalf("reply = %+v", reply)
			}
			var limit *UsageLimitError
			if outcome != nil && !errors.As(err, &limit) {
				t.Fatalf("error = %v is not a usage limit", err)
			}
		})
	}
}

func TestWakeSendsLaterWakesToTheNextProviderWithoutAHandoffWhileTheFirstIsLimited(t *testing.T) {
	fixture := newFallbackFixture()
	fixture.first.outcomes = []error{&UsageLimitError{Provider: "claude", ResetsAt: fixture.now.Add(2 * time.Hour)}}
	fixture.wake("first wake")

	fixture.now = fixture.now.Add(time.Hour)
	fixture.wake("second wake")

	if fixture.second.prompts[1] != "second wake" {
		t.Fatalf("a wake while the first is limited was %q, expected no handoff", fixture.second.prompts[1])
	}
}

func TestWakeReturnsToTheFirstProviderWithAHandoffAfterItsReset(t *testing.T) {
	fixture := newFallbackFixture()
	resetsAt := fixture.now.Add(2 * time.Hour)
	fixture.first.outcomes = []error{&UsageLimitError{Provider: "claude", ResetsAt: resetsAt}}
	fixture.wake("first wake")

	fixture.now = resetsAt
	fixture.wake("second wake")

	if len(fixture.first.prompts) != 2 || !strings.HasSuffix(fixture.first.prompts[1], "\nsecond wake") || !strings.Contains(fixture.first.prompts[1], "Another agent, codex,") {
		t.Fatalf("prompts to the first provider = %q", fixture.first.prompts)
	}
	if len(fixture.notices) != 2 || fixture.notices[1].Summary != "claude is answering again" {
		t.Fatalf("notices = %+v", fixture.notices)
	}
}

func TestWakeFailsNamingTheEarliestResetWhenEveryProviderIsLimited(t *testing.T) {
	fixture := newFallbackFixture()
	earlier, later := fixture.now.Add(2*time.Hour), fixture.now.Add(3*time.Hour)
	fixture.first.outcomes = []error{&UsageLimitError{Provider: "claude", ResetsAt: later}}
	fixture.second.outcomes = []error{&UsageLimitError{Provider: "codex", ResetsAt: earlier}}

	_, err := fixture.wake("wake")

	if err == nil || !strings.Contains(err.Error(), "every operator agent has reached its usage limit") ||
		!strings.Contains(err.Error(), describeMoment(earlier, fixture.now)) {
		t.Fatalf("error = %v", err)
	}
}

func TestWakeKeepsAProviderLimitedForAnHourWhenItDoesNotSayWhenItResets(t *testing.T) {
	fixture := newFallbackFixture()
	fixture.first.outcomes = []error{&UsageLimitError{Provider: "claude"}}
	fixture.wake("first wake")

	fixture.now = fixture.now.Add(59 * time.Minute)
	fixture.wake("second wake")
	fixture.now = fixture.now.Add(2 * time.Minute)
	fixture.wake("third wake")

	if len(fixture.first.prompts) != 2 || !strings.HasSuffix(fixture.first.prompts[1], "\nthird wake") {
		t.Fatalf("prompts to the first provider = %q", fixture.first.prompts)
	}
}

func TestWakeFailsWithoutTryingTheNextProviderWhenTheErrorIsNotAUsageLimit(t *testing.T) {
	fixture := newFallbackFixture()
	failure := errors.New("network unreachable")
	fixture.first.outcomes = []error{failure}

	_, err := fixture.wake("wake")

	if !errors.Is(err, failure) || len(fixture.second.prompts) != 0 {
		t.Fatalf("error = %v, prompts to the second provider = %q", err, fixture.second.prompts)
	}
}

func TestSetupGivesEachProviderItsOwnSavedConversationAndTheFirstTakesOverTheEarlierOne(t *testing.T) {
	provider := newFakeProvider()
	RegisterProvider("fake", func(settings ProviderSettings) (Provider, error) {
		provider.settings = settings
		return provider, nil
	})
	t.Cleanup(func() { providers.Unregister("fake") })
	text := "[operator]\nprovider = \"fake\"\n[mcp]\naddress = \"" + plugintest.FreeAddress(t) + "\"\n"
	host, err := hostWithOperator(t, text)
	if err != nil {
		t.Fatal(err)
	}
	earlierPath, err := host.StatePath(providerStateKind)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(earlierPath), 0o755); err != nil {
		t.Fatal(err)
	}
	saved := `{"session_id":"saved"}`
	if err := os.WriteFile(earlierPath, []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err = plugin.NewHost("config.toml", configtest.Load(t, "plugins = [\"operator\"]\n"+text), plugin.Registered())

	if err != nil {
		t.Fatal(err)
	}
	moved, readErr := os.ReadFile(provider.settings.StatePath)
	_, earlierErr := os.Stat(earlierPath)
	if readErr != nil || string(moved) != saved || !os.IsNotExist(earlierErr) || !strings.Contains(provider.settings.StatePath, "operator-provider-fake-") {
		t.Fatalf("state path %s: contents %q, error %v, earlier file error %v", provider.settings.StatePath, moved, readErr, earlierErr)
	}
}

func TestSetupFailsNamingTheSettingWhenAListedProviderIsNotRegistered(t *testing.T) {
	registerFake(t, newFakeProvider())
	text := "[operator]\nprovider = [\"fake\", \"nonsense\"]\n[mcp]\naddress = \"" + plugintest.FreeAddress(t) + "\"\n"

	_, err := hostWithOperator(t, text)

	if err == nil || !strings.Contains(err.Error(), `[operator] provider "nonsense" is not supported`) {
		t.Fatalf("error = %v", err)
	}
}

func TestWakeAddsNoHandoffWhenEveryTurnStartsFresh(t *testing.T) {
	fixture := newFallbackFixture()
	fixture.fallback.startsFresh = true
	fixture.first.outcomes = []error{&UsageLimitError{Provider: "claude"}}

	_, err := fixture.wake("the wake")

	if err != nil || len(fixture.second.prompts) != 1 || fixture.second.prompts[0] != "the wake" {
		t.Fatalf("prompts = %q, error = %v", fixture.second.prompts, err)
	}
}
