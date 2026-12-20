package apl

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentplans"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

type call struct {
	directory string
	arguments []string
}

type recordedCommands struct {
	mutex     sync.Mutex
	calls     []call
	responses map[string]string
	failure   error
}

func stubCommands(t *testing.T, responses map[string]string) *recordedCommands {
	t.Helper()
	recorded := &recordedCommands{responses: responses}
	original := shell.RunIn
	t.Cleanup(func() { shell.RunIn = original })
	shell.RunIn = func(directory string, arguments ...string) ([]byte, error) {
		recorded.mutex.Lock()
		defer recorded.mutex.Unlock()
		recorded.calls = append(recorded.calls, call{directory: directory, arguments: arguments})
		if recorded.failure != nil {
			return nil, recorded.failure
		}
		for subcommand, response := range recorded.responses {
			if slices.Contains(arguments, subcommand) {
				return []byte(response), nil
			}
		}
		return nil, errors.New("unexpected command " + strings.Join(arguments, " "))
	}
	return recorded
}

func (recorded *recordedCommands) only(t *testing.T) call {
	t.Helper()
	if len(recorded.calls) != 1 {
		t.Fatalf("calls = %v, expected one", recorded.calls)
	}
	return recorded.calls[0]
}

type namedProvider struct {
	name      string
	documents agentplans.Documents
	prefix    []string
}

func providers(t *testing.T) []namedProvider {
	t.Helper()
	defaulted, err := newApl(agentplans.DocumentsSettings{})
	if err != nil {
		t.Fatal(err)
	}
	external, err := newExternal(agentplans.DocumentsSettings{Command: []string{"agents", "docs"}})
	if err != nil {
		t.Fatal(err)
	}
	return []namedProvider{
		{name: "apl", documents: defaulted, prefix: []string{"apl"}},
		{name: "external", documents: external, prefix: []string{"agents", "docs"}},
	}
}

const (
	cannedNotes = `{"entries":[` +
		`{"hash":"d9c82430b8524b2dd7707b35c1b2163e5bf39ca7","date":"2026-12-11T19:48:16-08:00","author":"Garret Meier","doc":"plan/2026-12-11-try.md","text":"Step one landed in #12"},` +
		`{"hash":"0a1b2c3d4e5f60718293a4b5c6d7e8f901234567","date":"2026-12-10T09:05:00-08:00","author":"Avery Quinn","doc":"plan/2026-12-11-try.md","text":"First line of the note\nSecond line of the note"}` +
		`],"total":2}`
)

func TestEachProviderRunsItsCommandWithTheAplArgumentsInTheCheckout(t *testing.T) {
	cases := map[string]struct {
		run       func(agentplans.Documents) error
		arguments []string
	}{
		"listing": {func(documents agentplans.Documents) error { _, err := documents.List("/checkout"); return err }, []string{"ls", "--json"}},
		"types":   {func(documents agentplans.Documents) error { _, err := documents.Types("/checkout"); return err }, []string{"types", "--json"}},
		"notes of one document": {func(documents agentplans.Documents) error {
			_, err := documents.Notes("/checkout", "plan/a.md", 50)
			return err
		}, []string{"log", "plan/a.md", "--json", "-n", "50"}},
		"notes of every document": {func(documents agentplans.Documents) error { _, err := documents.Notes("/checkout", "", 20); return err }, []string{"log", "--json", "-n", "20"}},
		"a status change": {func(documents agentplans.Documents) error {
			return documents.SetStatus("/checkout", "plan/a.md", "active")
		}, []string{"set", "plan/a.md", "--status", "active"}},
	}
	for _, provider := range providers(t) {
		for description, example := range cases {
			t.Run(provider.name+" "+description, func(t *testing.T) {
				recorded := stubCommands(t, map[string]string{"--json": `{"files":[],"types":[],"entries":[]}`, "set": ""})

				err := example.run(provider.documents)

				expected := call{directory: "/checkout", arguments: append(slices.Clone(provider.prefix), example.arguments...)}
				if err != nil || !reflect.DeepEqual(recorded.only(t), expected) {
					t.Fatalf("calls = %v, err = %v, expected %v", recorded.calls, err, expected)
				}
			})
		}
	}
}

func TestListParsesTheFieldsOfEachDocument(t *testing.T) {
	stubCommands(t, map[string]string{"ls": `{"files": [{
		"file": "plan/sign-in.md", "path": "/cache/sign-in.md", "type": "plan",
		"meta": {"title": "Plan the sign-in form", "status": "active", "tags": ["auth"], "author": "Sign-in agent",
			"created": "2026-12-10", "updated": "2026-12-11", "pinned": true},
		"links": [{"branch": "feature/sign-in", "commit": "4f2a9c1"}]
	}]}`})
	documents := providers(t)[1].documents

	docs, err := documents.List("/checkout")

	expected := []agentplans.Doc{{
		File: "plan/sign-in.md", Path: "/cache/sign-in.md", Type: "plan", Title: "Plan the sign-in form", Status: "active",
		Tags: []string{"auth"}, Author: "Sign-in agent", Created: "2026-12-10", Updated: "2026-12-11", Pinned: true,
		Links: []agentplans.Link{{Branch: "feature/sign-in", Commit: "4f2a9c1"}},
	}}
	if err != nil || !reflect.DeepEqual(docs, expected) {
		t.Fatalf("docs = %+v, err = %v, expected %+v", docs, err, expected)
	}
}

func TestListOfOutputThatIsNotJsonNamesTheProgram(t *testing.T) {
	stubCommands(t, map[string]string{"ls": "not json"})
	for _, provider := range providers(t) {
		t.Run(provider.name, func(t *testing.T) {
			_, err := provider.documents.List("/checkout")

			if expected := "cannot read the output of " + provider.prefix[0] + " ls"; err == nil || !strings.Contains(err.Error(), expected) {
				t.Fatalf("err = %v, expected %q", err, expected)
			}
		})
	}
}

func TestListOfAMissingProgramIsAnErrorSayingItIsNotInstalled(t *testing.T) {
	recorded := stubCommands(t, nil)
	recorded.failure = fmt.Errorf("start agents: %w", exec.ErrNotFound)
	for _, provider := range providers(t) {
		t.Run(provider.name, func(t *testing.T) {
			_, err := provider.documents.List("/checkout")

			if expected := provider.prefix[0] + " is not installed"; !errors.Is(err, exec.ErrNotFound) || !strings.Contains(err.Error(), expected) {
				t.Fatalf("err = %v, expected %q", err, expected)
			}
		})
	}
}

func TestTypesMapEachTypeToItsStatuses(t *testing.T) {
	stubCommands(t, map[string]string{"types": `{"types":[{"name":"plan","statuses":["draft","active"]},{"name":"research","statuses":[]}]}`})

	statuses, err := providers(t)[0].documents.Types("/checkout")

	expected := map[string][]string{"plan": {"draft", "active"}, "research": {}}
	if err != nil || !reflect.DeepEqual(statuses, expected) {
		t.Fatalf("statuses = %v, err = %v, expected %v", statuses, err, expected)
	}
}

func TestNotesParseEachEntry(t *testing.T) {
	stubCommands(t, map[string]string{"log": cannedNotes})

	notes, err := providers(t)[0].documents.Notes("/checkout", "plan/2026-12-11-try.md", 50)

	if err != nil {
		t.Fatal(err)
	}
	expected := []agentplans.Note{
		{Hash: "d9c82430b8524b2dd7707b35c1b2163e5bf39ca7", Doc: "plan/2026-12-11-try.md", Author: "Garret Meier",
			Written: time.Date(2026, 12, 12, 3, 48, 16, 0, time.UTC), Text: "Step one landed in #12"},
		{Hash: "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567", Doc: "plan/2026-12-11-try.md", Author: "Avery Quinn",
			Written: time.Date(2026, 12, 10, 17, 5, 0, 0, time.UTC), Text: "First line of the note\nSecond line of the note"},
	}
	for index := range notes {
		notes[index].Written = notes[index].Written.UTC()
	}
	if !reflect.DeepEqual(notes, expected) {
		t.Fatalf("notes = %+v, expected %+v", notes, expected)
	}
}

func TestSetStatusReplacesAnUnknownCommandErrorWithWhatEachProviderSays(t *testing.T) {
	expected := map[string]string{
		"apl":      "changing a status needs apl 0.9.0 or later",
		"external": "[agent_plans] command cannot change a status",
	}
	for _, provider := range providers(t) {
		t.Run(provider.name, func(t *testing.T) {
			recorded := stubCommands(t, nil)
			recorded.failure = errors.New("error: unknown command 'set'")

			err := provider.documents.SetStatus("/checkout", "plan/a.md", "active")

			if err == nil || err.Error() != expected[provider.name] {
				t.Fatalf("err = %v, expected %q", err, expected[provider.name])
			}

			recorded.failure = errors.New("Invalid status")

			err = provider.documents.SetStatus("/checkout", "plan/a.md", "active")

			if err == nil || err.Error() != "Invalid status" {
				t.Fatalf("err = %v, expected the error of the command", err)
			}
		})
	}
}

func TestPathIsTheListedAbsolutePathOrTheFileWithinTheDocumentsDirectory(t *testing.T) {
	expected := map[string]string{"apl": "/checkout/.apl/plan/a.md", "external": "/checkout/plan/a.md"}
	for _, provider := range providers(t) {
		t.Run(provider.name, func(t *testing.T) {
			relative := provider.documents.Path("/checkout", agentplans.Doc{File: "plan/a.md", Path: "relative/a.md"})
			listed := provider.documents.Path("/checkout", agentplans.Doc{File: "plan/a.md", Path: "/cache/a.md"})

			if relative != expected[provider.name] || listed != "/cache/a.md" {
				t.Fatalf("paths = %q and %q", relative, listed)
			}
		})
	}
}

func TestOnlyAplHasADocumentsDirectoryWhoseGitHistoryNamesAuthors(t *testing.T) {
	found := map[string]string{}
	for _, provider := range providers(t) {
		found[provider.name] = provider.documents.Directory()
	}

	if expected := map[string]string{"apl": ".apl", "external": ""}; !reflect.DeepEqual(found, expected) {
		t.Fatalf("directories = %v, expected %v", found, expected)
	}
}

func TestTheDocumentsSettingsAreRejectedWhenTheCommandDoesNotFitTheProvider(t *testing.T) {
	cases := map[string]struct {
		build    func(agentplans.DocumentsSettings) (agentplans.Documents, error)
		command  []string
		expected string
	}{
		"apl with a command":       {newApl, []string{"agents"}, `[agent_plans] command is only read with documents = "external"`},
		"external without command": {newExternal, nil, `[agent_plans] command is required with documents = "external"`},
		"external empty command":   {newExternal, []string{}, "[agent_plans] command must start with a program"},
		"external blank program":   {newExternal, []string{"", "docs"}, "[agent_plans] command must start with a program"},
	}
	for description, example := range cases {
		t.Run(description, func(t *testing.T) {
			_, err := example.build(agentplans.DocumentsSettings{Command: example.command})

			if err == nil || err.Error() != example.expected {
				t.Fatalf("err = %v, expected %q", err, example.expected)
			}
		})
	}
}

type noAccounts struct{}

func (noAccounts) Logins(string, map[string]string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (noAccounts) PullRequests(string, []agentplans.Link) (map[agentplans.Link][]pullrequests.PullRequest, error) {
	return map[agentplans.Link][]pullrequests.PullRequest{}, nil
}

var registeredNoAccounts atomic.Bool

func startedBoard(t *testing.T, checkout, section string) *plugin.Model {
	t.Helper()
	if registeredNoAccounts.CompareAndSwap(false, true) {
		agentplans.RegisterProvider("no-accounts", func() (agentplans.Provider, error) { return noAccounts{}, nil })
	}
	text := fmt.Sprintf("plugins = [\"agent_plans\"]\n[agent_plans]\nprovider = \"no-accounts\"\nrepositories = [%q]\n%s", checkout, section)
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), plugin.Registered())
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	plugintest.Resize(t, model, 160, 40)
	plugintest.Start(t, model)
	return model
}

func TestTheDefaultConfigurationRunsAplInTheCheckoutAndGitInItsAplDirectoryAsItAlwaysHas(t *testing.T) {
	checkout := filepath.Join(t.TempDir(), "storefront")
	if err := os.MkdirAll(filepath.Join(checkout, ".apl"), 0o755); err != nil {
		t.Fatal(err)
	}
	recorded := stubCommands(t, map[string]string{
		"ls":    `{"files":[{"file":"plan/a.md","type":"plan","meta":{"title":"A plan","status":"active","updated":"2026-12-11"}}]}`,
		"types": `{"types":[{"name":"plan","statuses":["draft","active"]}]}`,
		"git":   "",
	})

	startedBoard(t, checkout, "")

	gitLog := []string{"git", "log", "--diff-filter=A", "--name-only", "--format=@%an%x00%ae%x00%H"}
	expected := []call{
		{directory: checkout, arguments: []string{"apl", "ls", "--json"}},
		{directory: checkout, arguments: []string{"apl", "types", "--json"}},
		{directory: filepath.Join(checkout, ".apl"), arguments: gitLog},
	}
	if !reflect.DeepEqual(recorded.calls, expected) {
		t.Fatalf("calls = %v, expected %v", recorded.calls, expected)
	}
}

func TestADocumentFromAnExternalProgramIsListedAndOpensFromItsPathWithItsNotes(t *testing.T) {
	checkout := t.TempDir()
	documentPath := filepath.Join(t.TempDir(), "sign-in.md")
	if err := os.WriteFile(documentPath, []byte("The form has two fields.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	recorded := stubCommands(t, map[string]string{
		"ls": `{"files":[{"file":"plan/sign-in.md","path":` + fmt.Sprintf("%q", documentPath) + `,"type":"plan",` +
			`"meta":{"title":"Plan the sign-in form","status":"active","author":"Sign-in agent","updated":"2026-12-11","pinned":true}}]}`,
		"types": `{"types":[{"name":"plan","statuses":["draft","active"]}]}`,
		"log":   cannedNotes,
	})
	model := startedBoard(t, checkout, "documents = \"external\"\ncommand = [\"agents\", \"docs\"]\n")

	line := lineContaining(model, "Plan the sign-in form")
	plugintest.Press(t, model, "enter")

	if !strings.Contains(line, "📌 Plan the sign-in form") || !strings.Contains(line, "Sign-in agent") {
		t.Fatalf("line = %q", line)
	}
	if lineContaining(model, "The form has two fields.") == "" || lineContaining(model, "Step one landed in #12") == "" {
		t.Fatalf("screen = %q", model.View())
	}
	for _, made := range recorded.calls {
		if !slices.Equal(made.arguments[:2], []string{"agents", "docs"}) || made.directory != checkout {
			t.Fatalf("call = %+v, expected only the configured command in the checkout", made)
		}
	}
}

func lineContaining(model *plugin.Model, text string) string {
	for _, line := range strings.Split(ansi.Strip(model.View()), "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

func TestTheExternalProviderChecksThatItsConfiguredProgramIsRunnable(t *testing.T) {
	original := shell.LookPath
	t.Cleanup(func() { shell.LookPath = original })
	var looked []string
	shell.LookPath = func(program string) (string, error) {
		looked = append(looked, program)
		return "", errors.New("not found")
	}

	var findings []plugin.Finding
	for _, check := range providers(t)[1].documents.Checks() {
		findings = append(findings, check.Run()...)
	}

	if !slices.Equal(looked, []string{"agents"}) || len(findings) != 1 || findings[0].Severity != plugin.Warning {
		t.Fatalf("looked up %q, findings = %+v", looked, findings)
	}
}
