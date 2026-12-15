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
		{"known kind", `kind = "watcher_chat"`, `kind = "operator_chat"`},
		{"known kind in single quotes", `kind = 'watcher_todo_done'`, `kind = 'operator_todo_done'`},
		{"other watcher_ string", `file = "watcher_instructions.md"`, `file = "watcher_instructions.md"`},
		{"dotted key", "watcher.chat = true", "operator.chat = true"},
		{"inline table key", "watcher = { chat = true }", "operator = { chat = true }"},
		{"key inside a table", "[x]\nwatcher_name = 1", "[x]\nwatcher_name = 1"},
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

func entryNames(t *testing.T, directory string) []string {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestMoveFromPrsMergesAnOldDirectoryIntoAnExistingNewOneOnlyWhenNothingCollides(t *testing.T) {
	for _, test := range []struct {
		name      string
		directory func(s setup, name string) string
		oldFiles  []string
		newFiles  []string
		collides  string
	}{
		{"configuration directory merges", func(s setup, name string) string { return filepath.Join(s.configurationDirectory, name) }, []string{"config.toml", "notes.txt"}, []string{"other.txt"}, ""},
		{"state directory merges", func(s setup, name string) string { return filepath.Join(s.stateDirectory, name) }, []string{"events.db", "events.db-wal"}, []string{"other.txt"}, ""},
		{"configuration directory collides", func(s setup, name string) string { return filepath.Join(s.configurationDirectory, name) }, []string{"config.toml", "notes.txt"}, []string{"config.toml"}, "config.toml"},
		{"state directory collides", func(s setup, name string) string { return filepath.Join(s.stateDirectory, name) }, []string{"events.db", "events.db-wal"}, []string{"events.db"}, "events.db"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newSetup(t)
			oldDirectory, newDirectory := test.directory(s, "prs"), test.directory(s, "opr")
			for _, name := range test.oldFiles {
				writeFile(t, filepath.Join(oldDirectory, name), "old "+name)
			}
			for _, name := range test.newFiles {
				writeFile(t, filepath.Join(newDirectory, name), "new "+name)
			}

			var out bytes.Buffer
			err := MoveFromPrs(s.newConfigurationPath, &out)

			if test.collides != "" {
				if err == nil || !strings.Contains(err.Error(), test.collides) || !strings.Contains(err.Error(), oldDirectory) || !strings.Contains(err.Error(), newDirectory) {
					t.Fatalf("error = %v, want it to name %s, %s, and %s", err, test.collides, oldDirectory, newDirectory)
				}
				if got := entryNames(t, oldDirectory); len(got) != len(test.oldFiles) {
					t.Errorf("old directory = %v, want it unchanged", got)
				}
				if got := entryNames(t, newDirectory); len(got) != len(test.newFiles) {
					t.Errorf("new directory = %v, want it unchanged", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if exists(oldDirectory) {
				t.Errorf("%s still exists", oldDirectory)
			}
			for _, name := range test.oldFiles {
				if got := readFile(t, filepath.Join(newDirectory, name)); got != "old "+name {
					t.Errorf("%s = %q, want the old file's content", name, got)
				}
			}
			for _, name := range test.newFiles {
				if got := readFile(t, filepath.Join(newDirectory, name)); got != "new "+name {
					t.Errorf("%s = %q, want the new file's content", name, got)
				}
			}
			if !strings.Contains(out.String(), oldDirectory) {
				t.Errorf("notice = %q, want it to report the move of %s", out.String(), oldDirectory)
			}
		})
	}
}

func TestMoveFromPrsRefusesWhenAStateFileAlreadyHasItsNewName(t *testing.T) {
	s := newSetup(t)
	s.writeOldSetup(t, oldConfigurationText)
	existing := filepath.Join(s.stateDirectory, "opr", plugin.StateFileName("feeds", s.newConfigurationPath))
	writeFile(t, existing, "newer")

	err := MoveFromPrs(s.newConfigurationPath, &bytes.Buffer{})

	if err == nil || !strings.Contains(err.Error(), existing) {
		t.Fatalf("error = %v, want it to name %s", err, existing)
	}
}

func TestMoveFromPrsRefusesAConfigurationPathInsideTheOldDirectory(t *testing.T) {
	s := newSetup(t)
	s.writeOldSetup(t, oldConfigurationText)

	err := MoveFromPrs(s.oldConfigurationPath, &bytes.Buffer{})

	if err == nil || !strings.Contains(err.Error(), s.newConfigurationPath) {
		t.Fatalf("error = %v, want it to name %s", err, s.newConfigurationPath)
	}
	if !exists(s.oldConfigurationPath) {
		t.Errorf("the old directory was moved")
	}
}

func TestMoveFromPrsLeavesAFileThatDoesNotUseTheWatcherPluginAlone(t *testing.T) {
	s := newSetup(t)
	text := "plugins = [\"pull_requests\"]\nname = \"watcher\"\n"
	s.writeOldSetup(t, text)

	run(t, s.newConfigurationPath)

	if got := readFile(t, s.newConfigurationPath); got != text {
		t.Errorf("configuration = %q, want it unchanged", got)
	}
	if exists(s.newConfigurationPath + ".before-opr") {
		t.Errorf("a backup was written for a file that did not change")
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

	if want := "PRS_CONFIG is no longer read; set OPR_CONFIG instead\n"; out != want {
		t.Errorf("notice = %q, want only %q", out, want)
	}
}
