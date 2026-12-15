package migration

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/plugin"
)

const oldConfigurationText = `# the watcher board
plugins = ["pull_requests", "events", "watcher"]

[mcp]
address = "127.0.0.1:47341"

[github]
repositories = ["acme/storefront"]

[watcher]
ignored_events = [{ board = "watcher", kind = "watcher_todo" }]
`

type setup struct {
	configurationDirectory string
	stateDirectory         string
	oldConfigurationPath   string
	newConfigurationPath   string
}

func newSetup(t *testing.T) setup {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("OPR_CONFIG", "")
	t.Setenv("PRS_CONFIG", "")
	configurationDirectory := filepath.Join(home, "config")
	return setup{
		configurationDirectory: configurationDirectory,
		stateDirectory:         filepath.Join(home, "state"),
		oldConfigurationPath:   filepath.Join(configurationDirectory, "prs", "config.toml"),
		newConfigurationPath:   filepath.Join(configurationDirectory, "opr", "config.toml"),
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func (s setup) writeOldSetup(t *testing.T, configurationText string) {
	t.Helper()
	writeFile(t, s.oldConfigurationPath, configurationText)
	writeFile(t, filepath.Join(s.stateDirectory, "prs", "events.db"), "events")
	for _, kind := range []string{"feeds", "boards", "watcher-todos"} {
		writeFile(t, filepath.Join(s.stateDirectory, "prs", plugin.StateFileName(kind, s.oldConfigurationPath)), kind)
	}
}

func run(t *testing.T, path string) string {
	t.Helper()
	var out bytes.Buffer
	if err := MoveFromPrs(path, &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestMoveFromPrsMovesAFullSetupAndKeepsItsStateReachable(t *testing.T) {
	s := newSetup(t)
	s.writeOldSetup(t, oldConfigurationText)

	run(t, s.newConfigurationPath)

	newState := filepath.Join(s.stateDirectory, "opr")
	for kind, text := range map[string]string{"feeds": "feeds", "boards": "boards", "operator-todos": "watcher-todos"} {
		if got := readFile(t, filepath.Join(newState, plugin.StateFileName(kind, s.newConfigurationPath))); got != text {
			t.Errorf("%s file = %q, want %q", kind, got, text)
		}
	}
	if got := readFile(t, filepath.Join(newState, "events.db")); got != "events" {
		t.Errorf("events.db = %q", got)
	}
	for _, old := range []string{filepath.Dir(s.oldConfigurationPath), filepath.Join(s.stateDirectory, "prs")} {
		if exists(old) {
			t.Errorf("%s still exists", old)
		}
	}
	file, err := config.Load(s.newConfigurationPath)
	if err != nil {
		t.Fatal(err)
	}
	if file.Plugins[2] != "operator" {
		t.Errorf("plugins = %v, want operator last", file.Plugins)
	}
	if err := file.Section("operator", &struct {
		IgnoredEvents []map[string]string `toml:"ignored_events"`
	}{}); err != nil {
		t.Errorf("[operator] table: %v", err)
	}
}

func TestRewriteLinesChangesOnlyThePluginNameAndKeepsTheRest(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{"table header", "[watcher]\n", "[operator]\n"},
		{"nested table header", "[watcher.chat]\n", "[operator.chat]\n"},
		{"array table header", "[[watcher.rules]]\n", "[[operator.rules]]\n"},
		{"double quoted name", `plugins = ["watcher"]`, `plugins = ["operator"]`},
		{"single quoted name", `plugins = ['watcher']`, `plugins = ['operator']`},
		{"prefixed kind", `kind = "watcher_chat"`, `kind = "operator_chat"`},
		{"comment line", "# [watcher] and \"watcher\"\n  # \"watcher_chat\"", "# [watcher] and \"watcher\"\n  # \"watcher_chat\""},
		{"longer word", `x = ["watchers", "stopwatcher", "a watcher"]`, `x = ["watchers", "stopwatcher", "a watcher"]`},
		{"other table", "[watchers]\nname = 1\n", "[watchers]\nname = 1\n"},
		{"indentation and carriage return", "  [watcher]\r\n", "  [operator]\r\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := rewriteLines(test.input); got != test.want {
				t.Errorf("rewriteLines(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func TestMoveFromPrsKeepsCommentsAndBacksUpTheOriginalBytes(t *testing.T) {
	s := newSetup(t)
	s.writeOldSetup(t, oldConfigurationText)

	run(t, s.newConfigurationPath)

	rewritten := readFile(t, s.newConfigurationPath)
	if !strings.HasPrefix(rewritten, "# the watcher board\n") {
		t.Errorf("comment changed: %q", rewritten)
	}
	if got := readFile(t, s.newConfigurationPath+".before-opr"); got != oldConfigurationText {
		t.Errorf("backup = %q, want the original", got)
	}
	info, err := os.Stat(s.newConfigurationPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestMoveFromPrsMovesNothingWhenTheNewDirectoryExists(t *testing.T) {
	for _, test := range []struct {
		name string
		old  func(s setup) string
		new  func(s setup) string
	}{
		{"configuration directory", func(s setup) string { return filepath.Dir(s.oldConfigurationPath) }, func(s setup) string { return filepath.Dir(s.newConfigurationPath) }},
		{"state directory", func(s setup) string { return filepath.Join(s.stateDirectory, "prs") }, func(s setup) string { return filepath.Join(s.stateDirectory, "opr") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newSetup(t)
			s.writeOldSetup(t, "plugins = []\n")
			if err := os.MkdirAll(test.new(s), 0o755); err != nil {
				t.Fatal(err)
			}

			run(t, s.newConfigurationPath)

			if !exists(test.old(s)) {
				t.Errorf("%s was moved", test.old(s))
			}
			if entries, _ := os.ReadDir(test.new(s)); len(entries) != 0 {
				t.Errorf("%s was written into", test.new(s))
			}
		})
	}
}

func TestMoveFromPrsPrintsNothingOnceTheSetupIsMoved(t *testing.T) {
	s := newSetup(t)
	s.writeOldSetup(t, oldConfigurationText)
	run(t, s.newConfigurationPath)

	out := run(t, s.newConfigurationPath)

	if out != "" {
		t.Errorf("second run wrote %q, want nothing", out)
	}
}

func TestMoveFromPrsKeepsAnExistingBackupOfTheConfiguration(t *testing.T) {
	s := newSetup(t)
	s.writeOldSetup(t, oldConfigurationText)
	run(t, s.newConfigurationPath)
	writeFile(t, s.newConfigurationPath, "plugins = [\"watcher\"]\n")

	out := run(t, s.newConfigurationPath)

	if got := readFile(t, s.newConfigurationPath+".before-opr"); got != oldConfigurationText {
		t.Errorf("backup = %q, want the first original", got)
	}
	if !strings.Contains(out, s.newConfigurationPath) {
		t.Errorf("a changed file should be reported: %q", out)
	}
}

func TestMoveFromPrsNoticeListsTheClaudeCommandsOnlyWithAnMCPAddress(t *testing.T) {
	for _, test := range []struct {
		name, text string
		wantAdd    bool
	}{
		{"with an address", oldConfigurationText, true},
		{"without an address", "plugins = [\"watcher\"]\n", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newSetup(t)
			s.writeOldSetup(t, test.text)

			out := run(t, s.newConfigurationPath)

			add := "claude mcp add --transport http --scope user opr http://127.0.0.1:47341/mcp"
			if got := strings.Contains(out, add); got != test.wantAdd {
				t.Errorf("notice has add command = %v, want %v:\n%s", got, test.wantAdd, out)
			}
			if got := strings.Contains(out, "claude mcp remove prs --scope user"); got != test.wantAdd {
				t.Errorf("notice has remove command = %v, want %v", got, test.wantAdd)
			}
		})
	}
}

func TestMoveFromPrsSaysThatPrsConfigIsNoLongerRead(t *testing.T) {
	s := newSetup(t)
	t.Setenv("PRS_CONFIG", "/somewhere/config.toml")

	out := run(t, s.newConfigurationPath)

	if !strings.Contains(out, "PRS_CONFIG is no longer read; set OPR_CONFIG instead") {
		t.Errorf("notice = %q", out)
	}
}
