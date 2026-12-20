package agentsessions

import (
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/config/configtest"
)

func settingsFrom(t *testing.T, text string) (settings, error) {
	t.Helper()
	return loadSettings(configtest.Load(t, text).Section, func(path string) (string, error) { return "/resolved/" + path, nil })
}

func TestSettingsLeaveTheProvidersUnsetAndDefaultTheHaikuRelayWhenTheTableIsMissing(t *testing.T) {
	loaded, err := settingsFrom(t, "")

	if err != nil || len(loaded.providers.names) != 0 || loaded.relayModel != "haiku" {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}
}

func TestSettingsReadTheProviderNamesFromEitherKeyAndRejectBadLists(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		expected []string
		relay    string
		failure  string
	}{
		{name: "a list and a relay model", text: "providers = [\"claude\", \"codex\"]\nrelay_model = \"sonnet\"", expected: []string{"claude", "codex"}, relay: "sonnet"},
		{name: "the single provider key", text: `provider = "codex"`, expected: []string{"codex"}, relay: "haiku"},
		{name: "both keys", text: "provider = \"claude\"\nproviders = [\"claude\"]", failure: "[agent_sessions] sets both provider and providers; use providers"},
		{name: "an empty list", text: `providers = []`, failure: "[agent_sessions] providers is empty; list at least one provider"},
		{name: "a repeated name", text: `providers = ["claude", "codex", "claude"]`, failure: `[agent_sessions] providers lists "claude" more than once`},
		{name: "an empty name", text: `providers = ["claude", ""]`, failure: "[agent_sessions] providers has an empty provider name"},
		{name: "an empty single provider", text: `provider = ""`, failure: "[agent_sessions] provider has an empty provider name"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			loaded, err := settingsFrom(t, "[agent_sessions]\n"+test.text+"\n")

			if test.failure != "" {
				if err == nil || !strings.Contains(err.Error(), test.failure) {
					t.Fatalf("error = %v, expected one containing %q", err, test.failure)
				}
				return
			}
			if err != nil || !slices.Equal(loaded.providers.names, test.expected) || loaded.relayModel != test.relay {
				t.Fatalf("settings = %+v, error = %v, expected %v and relay model %q", loaded, err, test.expected, test.relay)
			}
		})
	}
}

func TestSettingsRejectAnEmptyRelayModelNamingTheTableAndKey(t *testing.T) {
	_, err := settingsFrom(t, "[agent_sessions]\nrelay_model = \"\"\n")

	if err == nil || !strings.Contains(err.Error(), "[agent_sessions] relay_model") {
		t.Fatalf("error = %v", err)
	}
}

func TestSettingsReadTheWindowCommandAndLeaveItEmptyByDefault(t *testing.T) {
	configured, err := settingsFrom(t, "[agent_sessions]\nwindow_command = [\"kitty\", \"@\", \"launch\"]\n")
	missing, missingErr := settingsFrom(t, "")

	if err != nil || strings.Join(configured.windowCommand, " ") != "kitty @ launch" {
		t.Fatalf("settings = %+v, error = %v", configured, err)
	}
	if missingErr != nil || len(missing.windowCommand) != 0 {
		t.Fatalf("settings = %+v, error = %v", missing, missingErr)
	}
}

func TestSettingsRejectAWindowCommandOrCommandWithoutAProgramNamingTheTableAndKey(t *testing.T) {
	for _, key := range []string{"window_command", "command"} {
		for name, value := range map[string]string{"an empty list": "[]", "an empty first entry": `["", "launch"]`} {
			t.Run(key+" with "+name, func(t *testing.T) {
				_, err := settingsFrom(t, "[agent_sessions]\n"+key+" = "+value+"\n")

				if err == nil || !strings.Contains(err.Error(), "[agent_sessions] "+key) {
					t.Fatalf("error = %v", err)
				}
			})
		}
	}
}

func TestSettingsResolveACommandThatIsAPathAndLeaveANameForThePath(t *testing.T) {
	for configured, expected := range map[string]string{`["bin/agents", "--team"]`: "/resolved/bin/agents --team", `["agents"]`: "agents"} {
		loaded, err := settingsFrom(t, "[agent_sessions]\ncommand = "+configured+"\n")

		if err != nil || strings.Join(loaded.command, " ") != expected {
			t.Errorf("command = %q, error = %v", loaded.command, err)
		}
	}
}

func TestSettingsMarkDefaultsToTheRobotAndMayBeEmptied(t *testing.T) {
	for text, expected := range map[string]string{"": defaultMark, "[agent_sessions]\nmark = \"\"\n": "", "[agent_sessions]\nmark = \"*\"\n": "*"} {
		loaded, err := settingsFrom(t, text)

		if err != nil || loaded.mark != expected {
			t.Errorf("mark = %q, error = %v, expected %q", loaded.mark, err, expected)
		}
	}
}
