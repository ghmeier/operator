package operator

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func TestSetupFailsWithoutAnMCPAddressSayingWhy(t *testing.T) {
	registerFake(t, newFakeProvider())

	_, err := hostWithOperator(t, "[operator]\nprovider = \"fake\"\n")

	expected := "[operator] needs [mcp] address, because the operator agent reads the board through opr's tools"
	if err == nil || !strings.Contains(err.Error(), expected) {
		t.Fatalf("error = %v", err)
	}
}

func TestSetupGivesTheProviderTheModelTheServerAndTheInstructionsWithTheirOwn(t *testing.T) {
	provider := newFakeProvider()
	registerFake(t, provider)
	text := "[operator]\nprovider = \"fake\"\nmodel = \"opus\"\ntiers = [\"my_drafts\"]\ninstructions = \"Prefer squash merges.\"\n[mcp]\naddress = \"" + plugintest.FreeAddress(t) + "\"\n"

	host, err := hostWithOperator(t, text)

	if err != nil {
		t.Fatal(err)
	}
	settings := provider.settings
	if settings.Model != "opus" || settings.ToolServerURL != host.ToolServerURL() {
		t.Fatalf("settings = %+v", settings)
	}
	instructions, err := settings.Instructions()
	if err != nil || !strings.HasPrefix(instructions, fixedInstructions([]string{"my_drafts"})) || !strings.HasSuffix(instructions, "Prefer squash merges.") {
		t.Fatalf("instructions = %q, error = %v", instructions, err)
	}
}

func TestInstructionsFileComesAfterTheFixedTextAndBeforeTheInstructionsAndIsReadEveryTurn(t *testing.T) {
	provider := newFakeProvider()
	registerFake(t, provider)
	path := filepath.Join(t.TempDir(), "more.md")
	if err := os.WriteFile(path, []byte("Prefer small changes.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	text := "[operator]\nprovider = \"fake\"\ninstructions = \"Be brief.\"\ninstructions_file = " + strconv.Quote(path) + "\n[mcp]\naddress = \"" + plugintest.FreeAddress(t) + "\"\n"
	if _, err := hostWithOperator(t, text); err != nil {
		t.Fatal(err)
	}

	bare, bareErr := instructionsFor(settings{tiers: defaultTiers, instructions: "  \n"}, false)
	first, firstErr := provider.settings.Instructions()
	os.WriteFile(path, []byte("Prefer large changes."), 0o600)
	second, secondErr := provider.settings.Instructions()
	os.Remove(path)
	_, thirdErr := provider.settings.Instructions()

	if bareErr != nil || bare != fixedInstructions(defaultTiers) {
		t.Fatalf("instructions without any added text = %q, error = %v", bare, bareErr)
	}
	if firstErr != nil || first != fixedInstructions(defaultTiers)+"\n\nPrefer small changes.\n\nBe brief." {
		t.Fatalf("first = %q, error = %v", first, firstErr)
	}
	if secondErr != nil || !strings.Contains(second, "Prefer large changes.") || strings.Contains(second, "small") {
		t.Fatalf("second = %q, error = %v", second, secondErr)
	}
	if thirdErr == nil || !strings.Contains(thirdErr.Error(), "[operator] instructions_file") {
		t.Fatalf("error after the file is gone = %v", thirdErr)
	}
}

func TestEventPublishedOnTheHostWakesTheProvider(t *testing.T) {
	provider := newFakeProvider()
	registerFake(t, provider)
	original := settleDelay
	settleDelay = time.Millisecond
	t.Cleanup(func() { settleDelay = original })
	publisher := &publisherPlugin{}
	text := "[operator]\nprovider = \"fake\"\n[mcp]\naddress = \"" + plugintest.FreeAddress(t) + "\"\n"
	host, err := hostWithOperator(t, text, publisher)
	if err != nil {
		t.Fatal(err)
	}
	plugintest.ServeTools(t, host.ToolServerURL(), host.Model())

	publisher.host.Publish(replyEvent("storefront-1: Fixed the test."))

	select {
	case prompt := <-provider.prompts:
		if !strings.Contains(prompt, "storefront-1: Fixed the test.") {
			t.Fatalf("prompt = %q", prompt)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the provider was never woken")
	}
}

func TestSetupFailsNamingTheFileWhenTheSavedTodosAreNotValidJSON(t *testing.T) {
	provider := newFakeProvider()
	registerFake(t, provider)
	text := "[operator]\nprovider = \"fake\"\n[mcp]\naddress = \"" + plugintest.FreeAddress(t) + "\"\n"
	host, err := hostWithOperator(t, text)
	if err != nil {
		t.Fatal(err)
	}
	path, err := host.StatePath(todoStateKind)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err = plugin.NewHost("config.toml", configtest.Load(t, "plugins = [\"operator\"]\n"+text), plugin.Registered())

	if err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("err = %v, want one naming %s", err, path)
	}
}
