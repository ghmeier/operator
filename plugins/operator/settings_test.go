package operator

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/config/configtest"
)

func TestSettingsDefaultWhenTheTableIsMissing(t *testing.T) {
	loaded, err := loadSettings(configtest.Load(t, "").Section, configtest.ResolveIn(t.TempDir()))

	expected := settings{providerNames: []string{"claude"}, maxTurnsPerHour: 30, tiers: []string{"my_drafts", "my_awaiting_review", "my_reviewed"}, ignoredEvents: defaultIgnoredEvents}
	if err != nil || !reflect.DeepEqual(loaded, expected) {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}
}

func TestSettingsReadEveryKey(t *testing.T) {
	text := "[operator]\nprovider = \"other\"\nmodel = \"opus\"\nmax_turns_per_hour = 5\ninstructions = \"Be brief.\"\n"

	loaded, err := loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()))

	expected := settings{providerNames: []string{"other"}, model: "opus", maxTurnsPerHour: 5, instructions: "Be brief.", tiers: defaultTiers, ignoredEvents: defaultIgnoredEvents}
	if err != nil || !reflect.DeepEqual(loaded, expected) {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}
}

func TestSettingsRejectAnEmptyModelNamingTheTableAndKey(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "[operator]\nmodel = \"\"\n").Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), "[operator] model") {
		t.Fatalf("error = %v", err)
	}
}

func TestSettingsRejectFewerThanOneTurnPerHourNamingTheTableAndKey(t *testing.T) {
	for _, value := range []string{"0", "-3"} {
		_, err := loadSettings(configtest.Load(t, "[operator]\nmax_turns_per_hour = "+value+"\n").Section, configtest.ResolveIn(t.TempDir()))

		if err == nil || !strings.Contains(err.Error(), "[operator] max_turns_per_hour") {
			t.Fatalf("value %s: error = %v", value, err)
		}
	}
}

func TestSettingsReadIgnoredEventsWithABoardAKindOrBothAndReplaceTheDefault(t *testing.T) {
	text := "[operator]\nignored_events = [\n  { board = \"workflows:CI\" },\n  { kind = \"run_started\" },\n  { board = \"workflows:Deploys\", kind = \"run_failed\" },\n]\n"

	loaded, err := loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()))

	expected := []ignoredEvent{{board: "workflows:CI"}, {kind: "run_started"}, {board: "workflows:Deploys", kind: "run_failed"}}
	if err != nil || !reflect.DeepEqual(loaded.ignoredEvents, expected) {
		t.Fatalf("ignored events = %+v, error = %v", loaded.ignoredEvents, err)
	}
}

func TestSettingsIgnoreNothingForAnEmptyIgnoredEventsList(t *testing.T) {
	loaded, err := loadSettings(configtest.Load(t, "[operator]\nignored_events = []\n").Section, configtest.ResolveIn(t.TempDir()))

	if err != nil || len(loaded.ignoredEvents) != 0 {
		t.Fatalf("ignored events = %+v, error = %v", loaded.ignoredEvents, err)
	}
}

func TestSettingsRejectAnIgnoredEventsEntryWithNeitherBoardNorKindNamingTheEntry(t *testing.T) {
	text := "[operator]\nignored_events = [{ kind = \"opened\" }, {}]\n"

	_, err := loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), "[operator] ignored_events entry 2") {
		t.Fatalf("error = %v", err)
	}
}

func TestNewProviderBuildsTheRegisteredProviderWithTheSettings(t *testing.T) {
	expected := newFakeProvider()
	registerFake(t, expected)

	provider, err := newProvider("fake", ProviderSettings{Model: "opus"})

	if err != nil || provider != Provider(expected) || expected.settings.Model != "opus" {
		t.Fatalf("provider = %v, error = %v, settings = %+v", provider, err, expected.settings)
	}
}

func TestSettingsReadTiersAndEffort(t *testing.T) {
	loaded, err := loadSettings(configtest.Load(t, "[operator]\ntiers = [\"my_drafts\", \"others\"]\neffort = \"xhigh\"\n").Section, configtest.ResolveIn(t.TempDir()))

	if err != nil || !reflect.DeepEqual(loaded.tiers, []string{"my_drafts", "others"}) || loaded.effort != "xhigh" {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}
}

func TestSettingsRejectAnUnknownOrRepeatedTierNamingTheKeyAndListingTheValidOnes(t *testing.T) {
	for _, list := range []string{"[\"nonsense\"]", "[\"others\", \"others\"]"} {
		_, err := loadSettings(configtest.Load(t, "[operator]\ntiers = "+list+"\n").Section, configtest.ResolveIn(t.TempDir()))

		if err == nil || !strings.Contains(err.Error(), "[operator] tiers") || !strings.Contains(err.Error(), "my_drafts") {
			t.Fatalf("list %s: error = %v", list, err)
		}
	}
}

func TestSettingsRejectAnEffortThatIsNotOneOfTheLevelsNamingTheKey(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "[operator]\neffort = \"extreme\"\n").Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), "[operator] effort") || !strings.Contains(err.Error(), "xhigh") {
		t.Fatalf("error = %v", err)
	}
}

func TestSettingsResolveTheInstructionsFileAgainstTheConfigurationDirectoryOrTheHomeDirectory(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "more.md"), []byte("More."), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, err := loadSettings(configtest.Load(t, "[operator]\ninstructions_file = \"more.md\"\n").Section, configtest.ResolveIn(directory))

	if err != nil || loaded.instructionsFile != filepath.Join(directory, "more.md") {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "more.md"), []byte("More."), 0o600); err != nil {
		t.Fatal(err)
	}

	fromHome, err := loadSettings(configtest.Load(t, "[operator]\ninstructions_file = \"~/more.md\"\n").Section, configtest.ResolveIn(t.TempDir()))

	if err != nil || fromHome.instructionsFile != filepath.Join(home, "more.md") {
		t.Fatalf("settings = %+v, error = %v", fromHome, err)
	}
}

func TestSettingsRejectAMissingInstructionsFileNamingTheKey(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "[operator]\ninstructions_file = \"missing.md\"\n").Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), "[operator] instructions_file") {
		t.Fatalf("error = %v", err)
	}
}

func TestSettingsRejectAnInstructionsFileThatIsADirectory(t *testing.T) {
	directory := t.TempDir()

	_, err := loadSettings(configtest.Load(t, "[operator]\ninstructions_file = "+strconv.Quote(directory)+"\n").Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), "[operator] instructions_file") {
		t.Fatalf("error = %v", err)
	}
}

func TestSettingsReadTheProviderAsAStringOrAListAndRejectWhatCannotBeTried(t *testing.T) {
	cases := []struct {
		name     string
		value    string
		expected []string
		failure  string
	}{
		{name: "a string", value: `"codex"`, expected: []string{"codex"}},
		{name: "a list", value: `["claude", "codex"]`, expected: []string{"claude", "codex"}},
		{name: "an empty list", value: `[]`, failure: "[operator] provider must name at least one"},
		{name: "a repeat", value: `["claude", "codex", "claude"]`, failure: `[operator] provider names "claude" more than once`},
		{name: "an empty name", value: `["claude", ""]`, failure: "[operator] provider must not contain an empty name"},
		{name: "a number", value: `3`, failure: "[operator] provider must be a name or a list of names"},
		{name: "a list of numbers", value: `[1]`, failure: "[operator] provider must be a name or a list of names"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			loaded, err := loadSettings(configtest.Load(t, "[operator]\nprovider = "+test.value+"\n").Section, configtest.ResolveIn(t.TempDir()))

			if test.failure != "" {
				if err == nil || !strings.Contains(err.Error(), test.failure) {
					t.Fatalf("error = %v, expected one containing %q", err, test.failure)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(loaded.providerNames, test.expected) {
				t.Fatalf("provider names = %q, error = %v", loaded.providerNames, err)
			}
		})
	}
}
