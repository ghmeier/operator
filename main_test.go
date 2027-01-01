package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/plugin"
)

// buildHostFromText writes the text as a configuration file and builds the host from it,
// returning the file's path so that error tests can check the message names it.
func buildHostFromText(t *testing.T, text string) (string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := buildHost(path)
	return path, err
}

// assertRejectedNamingTheFileOnce checks that the message names the file exactly once, and
// every one of the given parts.
func assertRejectedNamingTheFileOnce(t *testing.T, text string, parts ...string) {
	t.Helper()
	path, err := buildHostFromText(t, text)
	if err == nil {
		t.Fatalf("expected an error containing %q", parts)
	}
	if strings.Count(err.Error(), path) != 1 {
		t.Fatalf("error %q should name the file %s exactly once", err, path)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("error %q should contain %q", err, part)
		}
	}
}

// validGithubTable is a [github] table that its provider accepts.
const validGithubTable = "[github]\nrepositories = [\"a/b\"]\n"

func TestBuildHostAcceptsTheStarterConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := config.WriteStarter(path); err != nil {
		t.Fatal(err)
	}

	_, err := buildHost(path)

	if err != nil {
		t.Fatal(err)
	}
}

// uncommentExamples turns the commented example tables and keys of the starter into settings, so
// that a test can load them. A commented line counts when, once its leading "# " is removed, it is
// a table header or a key assignment, and the key is not already set in that table. A value that
// starts an array and continues on the following lines is uncommented through its closing bracket.
func uncommentExamples(starter string) string {
	tableHeader := regexp.MustCompile(`^\[\[?[a-z_.]+\]\]?\s*$`)
	keyAssignment := regexp.MustCompile(`^([a-z_]+) = `)
	setKeys := map[string]bool{}
	openBrackets := 0
	var lines []string
	for line := range strings.SplitSeq(starter, "\n") {
		text, wasComment := strings.CutPrefix(line, "# ")
		if openBrackets > 0 {
			line = text
			openBrackets += strings.Count(line, "[") - strings.Count(line, "]")
			lines = append(lines, line)
			continue
		}
		if !wasComment {
			text = line
		}
		if tableHeader.MatchString(text) {
			setKeys = map[string]bool{}
			lines = append(lines, text)
			continue
		}
		if match := keyAssignment.FindStringSubmatch(text); match != nil && !setKeys[match[1]] {
			setKeys[match[1]] = true
			openBrackets = strings.Count(text, "[") - strings.Count(text, "]")
			lines = append(lines, text)
			continue
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// replaceInStarter replaces the first occurrence of the example, and fails the test when the starter
// no longer has it, so that a change to the starter does not leave an example unchecked.
func replaceInStarter(t *testing.T, text, example, replacement string) string {
	t.Helper()
	if !strings.Contains(text, example) {
		t.Fatalf("the starter no longer contains %q", example)
	}
	return strings.Replace(text, example, replacement, 1)
}

func TestBuildHostAcceptsEveryExampleInTheStarterConfiguration(t *testing.T) {
	directory := t.TempDir()
	checkout := filepath.Join(directory, "checkout")
	if err := os.MkdirAll(filepath.Join(checkout, ".apl"), 0o755); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, registered := range plugin.Registered() {
		names = append(names, strconv.Quote(registered.Name()))
	}
	text := uncommentExamples(config.Starter())
	text = replaceInStarter(t, text, "plugins = [\"pull_requests\"]\n", "plugins = ["+strings.Join(names, ", ")+"]\n")
	text = replaceInStarter(t, text, `repositories = ["~/git/your-repository"]`, "repositories = ["+strconv.Quote(checkout)+"]")
	text = replaceInStarter(t, text, `database = ""`, "database = "+strconv.Quote(filepath.Join(directory, "events.db")))
	for _, example := range []string{"[requests]", "[[github_issues.sources]]", "[[shortcut.sources]]", "[agent_plans]", "[agent_sessions]", "[operator]", "[events]", "[workflows]", "[tickets]", "[mcp]", "[[workflows.sections]]"} {
		if !strings.Contains(text, "\n"+example+"\n") {
			t.Fatalf("the starter has no %s table to try; the examples were not uncommented", example)
		}
	}
	path := filepath.Join(directory, "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := buildHost(path)

	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
}

func TestBuildHostSetsUpEveryReaderOfTheSharedRepositoriesWithoutTheirTables(t *testing.T) {
	text := "plugins = [\"pull_requests\", \"requests\", \"workflows\"]\nrepositories = [\"a/b\"]\n"

	_, err := buildHostFromText(t, text)

	if err != nil {
		t.Fatal(err)
	}
}

func TestBuildHostAcceptsTheExampleInTheGuideToConnectingAnAgent(t *testing.T) {
	guide, err := os.ReadFile(filepath.Join("docs", "connecting-an-agent.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, fenced, opened := strings.Cut(string(guide), "```toml\n")
	example, _, closed := strings.Cut(fenced, "```")
	if !opened || !closed {
		t.Fatal("the guide has no toml example")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	_, err = buildHostFromText(t, example)

	if err != nil {
		t.Fatalf("%v\n%s", err, example)
	}
}

func TestBuildHostRejectsASectionNoPluginReads(t *testing.T) {
	assertRejectedNamingTheFileOnce(t, validGithubTable+"[gitlab]\nrepositories = [\"a/b\"]\n", "[gitlab]")
}

func TestBuildHostRejectsAnUnknownKeyInASectionNamingTheSectionAndTheKey(t *testing.T) {
	assertRejectedNamingTheFileOnce(t, "[github]\nrepositories = [\"a/b\"]\nreview_teem = \"x\"\n", "[github]", "review_teem")
	assertRejectedNamingTheFileOnce(t, "[pull_requests]\nclone_rot = \"~/code\"\n"+validGithubTable, "[pull_requests]", "clone_rot")
}

func TestBuildHostRejectsAPluginThatIsNotRegisteredAndListsTheRegisteredOnes(t *testing.T) {
	assertRejectedNamingTheFileOnce(t, `plugins = ["calendar"]`, `"calendar"`, "pull_requests")
}

func TestBuildHostTellsAWatcherPluginThatItIsNowOperator(t *testing.T) {
	assertRejectedNamingTheFileOnce(t, `plugins = ["watcher"]`, `"watcher"`, "[watcher] is now [operator]")
}

func TestBuildHostRejectsAProviderThatIsNotRegistered(t *testing.T) {
	assertRejectedNamingTheFileOnce(t, "[pull_requests]\nprovider = \"gitlab\"\n", `"gitlab"`)
}

func TestBuildHostRejectsTheOldShapeWhereRepositoriesLiveInPullRequests(t *testing.T) {
	assertRejectedNamingTheFileOnce(t, "[pull_requests]\nrepositories = [\"a/b\"]\n", "repositories", "[github]")
	assertRejectedNamingTheFileOnce(t, "[pull_requests]\nreview_team = \"x\"\n", "review_team", "[github]")
}

func TestBuildHostSetsUpRequestsWithAnyOtherPluginOffAndTheOthersWithoutRequests(t *testing.T) {
	all := []string{"pull_requests", "requests", "agent_plans", "agent_sessions", "operator"}
	checkout := t.TempDir()
	if err := os.Mkdir(filepath.Join(checkout, ".apl"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	providerTables := map[string]string{"pull_requests": validGithubTable, "requests": "[[github_issues.sources]]\nrepository = \"a/b\"\n"}
	sections := fmt.Sprintf("[agent_plans]\nrepositories = [%q]\n[agent_sessions]\nproviders = [\"claude\"]\n[mcp]\naddress = \"127.0.0.1:8317\"\n", checkout)
	for _, off := range all {
		t.Run("without "+off, func(t *testing.T) {
			var enabled []string
			var tables strings.Builder
			tables.WriteString(sections)
			for _, name := range all {
				if name != off {
					enabled = append(enabled, strconv.Quote(name))
					tables.WriteString(providerTables[name])
				}
			}

			_, err := buildHostFromText(t, "plugins = ["+strings.Join(enabled, ", ")+"]\n"+tables.String())

			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func isolatePrsSetup(t *testing.T) (oldDirectory, newDirectory string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("OPR_CONFIG", "")
	t.Setenv("PRS_CONFIG", "")
	oldDirectory = filepath.Join(home, "config", "prs")
	if err := os.MkdirAll(oldDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	return oldDirectory, filepath.Join(home, "config", "opr")
}

func TestMoveFromPrsUnlessReadOnlyLeavesTheSetupWhereItIsForOnce(t *testing.T) {
	oldDirectory, newDirectory := isolatePrsSetup(t)

	err := moveFromPrsUnlessReadOnly(filepath.Join(newDirectory, "config.toml"), true, &bytes.Buffer{})

	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldDirectory); err != nil {
		t.Errorf("the old directory was touched: %v", err)
	}
	if _, err := os.Stat(newDirectory); err == nil {
		t.Errorf("%s was created", newDirectory)
	}
}

func TestMoveFromPrsUnlessReadOnlyNamesBothPathsAndLeavesTheConfigurationAloneWhenAMoveFails(t *testing.T) {
	oldDirectory, newDirectory := isolatePrsSetup(t)
	text := "plugins = [\"watcher\"]\n"
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Dir(oldDirectory)
	if err := os.Chmod(parent, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(parent, 0o755) })

	err := moveFromPrsUnlessReadOnly(path, false, &bytes.Buffer{})

	if err == nil || !strings.Contains(err.Error(), oldDirectory) || !strings.Contains(err.Error(), newDirectory) {
		t.Fatalf("error = %v, want it to name %s and %s", err, oldDirectory, newDirectory)
	}
	if got, _ := os.ReadFile(path); string(got) != text {
		t.Errorf("configuration = %q, want it unchanged", got)
	}
}

func TestTheProviderTablesOfAPluginThatIsOffStayInTheFile(t *testing.T) {
	cases := map[string]string{
		"pull_requests": "",
		"requests":      "\n[[github_issues.sources]]\nrepository = \"acme/reports\"\n[[shortcut.sources]]\nrepository = \"acme/reports\"\n",
	}

	for name, tables := range cases {
		t.Run(name, func(t *testing.T) {
			text, err := config.Edit(config.Starter(), config.Changes{Plugins: []string{}})
			if err != nil {
				t.Fatal(err)
			}
			file, err := config.Parse("config.toml", text+tables)
			if err != nil {
				t.Fatal(err)
			}

			_, err = plugin.NewHost("config.toml", file, plugin.Registered())

			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPortableHarnessConfiguration(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	const base = `plugins = ["agent_sessions", "operator"]
[agent_sessions]
providers = ["pi", "antigravity", "codex", "claude"]
[mcp]
address = "127.0.0.1:8317"
[operator]
`
	for _, provider := range []string{`provider = "pi"`, `provider = "antigravity"`, `provider = "external"
command = ["my-agent", "--print"]`, `provider = ["claude", "pi"]`} {
		if _, err := buildHostFromText(t, base+provider); err != nil {
			t.Fatal(provider, err)
		}
	}
	for _, settings := range []string{`provider = "external"`, `provider = "external"
command = []`, `provider = "external"
command = [""]`, `provider = "pi"
command = ["other"]`} {
		assertRejectedNamingTheFileOnce(t, base+settings, "[operator]", "command")
	}
}
