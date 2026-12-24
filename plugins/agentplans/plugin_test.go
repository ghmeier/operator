package agentplans

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

type doc struct {
	file, kind, title, status, updated, body string
	author, path                             string
	pinned                                   bool
	links                                    []Link
	tags                                     []string
}

type fakeApl struct {
	mutex        sync.Mutex
	docs         map[string][]Doc
	listErrors   map[string]error
	statuses     map[string][]string
	typesError   error
	setError     error
	gitLog       string
	gitError     error
	notes        []Note
	notesError   error
	calls        []call
	provider     *fakeProvider
	notInstalled bool
}

type fakeProvider struct {
	mutex        sync.Mutex
	loginByEmail map[string]string
	err          error
	asked        [][]string

	pullRequestsByLink map[Link][]pullrequests.PullRequest
	linksAsked         [][]Link
	repositoriesAsked  []string
}

func (provider *fakeProvider) PullRequests(directory, repository string, links []Link) (map[Link][]pullrequests.PullRequest, error) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	provider.linksAsked = append(provider.linksAsked, links)
	provider.repositoriesAsked = append(provider.repositoriesAsked, repository)
	found := map[Link][]pullrequests.PullRequest{}
	for _, link := range links {
		found[link] = provider.pullRequestsByLink[link]
	}
	return found, nil
}

func (provider *fakeProvider) Logins(directory, repository string, commitByEmail map[string]string) (map[string]string, error) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	emails := slices.Sorted(maps.Keys(commitByEmail))
	provider.asked = append(provider.asked, emails)
	provider.repositoriesAsked = append(provider.repositoriesAsked, repository)
	found := map[string]string{}
	for _, email := range emails {
		if login, matched := provider.loginByEmail[email]; matched {
			found[email] = login
		}
	}
	return found, provider.err
}

func gitEntry(name, email, commit string, files ...string) string {
	return "@" + name + "\x00" + email + "\x00" + commit + "\n" + strings.Join(files, "\n") + "\n\n"
}

func defaultStatuses() map[string][]string {
	return map[string][]string{
		"plan":     {"draft", "active", "completed", "archived"},
		"handoff":  {"open", "picked-up", "closed"},
		"research": {},
	}
}

var cannedNotes = []Note{
	{Hash: "d9c82430b8524b2dd7707b35c1b2163e5bf39ca7", Doc: "plan/2026-12-11-try.md", Author: "Garret Meier",
		Written: time.Date(2026, 12, 12, 3, 48, 16, 0, time.UTC), Text: "Step one landed in #12"},
	{Hash: "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567", Doc: "plan/2026-12-11-try.md", Author: "Avery Quinn",
		Written: time.Date(2026, 12, 10, 17, 5, 0, 0, time.UTC), Text: "First line of the note\nSecond line of the note"},
}

type call struct {
	directory string
	arguments []string
}

func (apl *fakeApl) newCheckout(t *testing.T, name string, docs ...doc) string {
	t.Helper()
	path := checkoutIn(t, t.TempDir(), name)
	var listed []Doc
	for _, example := range docs {
		file := filepath.Join(path, ".apl", example.file)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(example.body), 0o644); err != nil {
			t.Fatal(err)
		}
		listed = append(listed, Doc{File: example.file, Type: example.kind, Title: example.title, Status: example.status, Tags: example.tags, Updated: example.updated, Links: example.links, Author: example.author, Path: example.path, Pinned: example.pinned})
	}
	apl.docs[path] = listed
	return path
}

func installFakeApl(t *testing.T, missing bool) *fakeApl {
	t.Helper()
	apl := &fakeApl{
		docs: map[string][]Doc{}, listErrors: map[string]error{}, statuses: defaultStatuses(),
		notInstalled: missing, provider: &fakeProvider{loginByEmail: map[string]string{}},
	}
	providers.Unregister("github")
	providers.Register("github", func() (Provider, error) { return apl.provider, nil })
	t.Cleanup(func() { providers.Unregister("github") })
	documentsProviders.Unregister("apl")
	documentsProviders.Register("apl", func(DocumentsSettings) (Documents, error) { return apl, nil })
	t.Cleanup(func() { documentsProviders.Unregister("apl") })
	original := shell.RunIn
	t.Cleanup(func() { shell.RunIn = original })
	shell.RunIn = func(directory string, arguments ...string) ([]byte, error) {
		if !missing && filepath.Base(directory) != ".apl" {
			return original(directory, arguments...)
		}
		apl.record(directory, arguments...)
		return []byte(apl.gitLog), apl.gitError
	}
	return apl
}

func (apl *fakeApl) record(directory string, arguments ...string) {
	apl.mutex.Lock()
	defer apl.mutex.Unlock()
	apl.calls = append(apl.calls, call{directory: directory, arguments: arguments})
}

func (apl *fakeApl) List(checkout string) ([]Doc, error) {
	apl.record(checkout, "ls")
	if apl.notInstalled {
		return nil, fmt.Errorf("apl is not installed, so there are no plans to list: %w", exec.ErrNotFound)
	}
	return apl.docs[checkout], apl.listErrors[checkout]
}

func (apl *fakeApl) Types(checkout string) (map[string][]string, error) {
	apl.record(checkout, "types")
	if apl.typesError != nil {
		return nil, apl.typesError
	}
	return apl.statuses, nil
}

func (apl *fakeApl) Notes(checkout, file string, limit int) ([]Note, error) {
	apl.record(checkout, "log", file)
	return apl.notes, apl.notesError
}

func (apl *fakeApl) SetStatus(checkout, file, status string) error {
	apl.record(checkout, "set", file, status)
	return apl.setError
}

func (apl *fakeApl) Path(checkout string, doc Doc) string {
	if filepath.IsAbs(doc.Path) {
		return doc.Path
	}
	return filepath.Join(checkout, ".apl", doc.File)
}

func (apl *fakeApl) Directory() string { return ".apl" }

func (apl *fakeApl) FirstDocumentCommand() string { return "apl new plan <name>" }

func (apl *fakeApl) Checks() []plugin.Check { return nil }

var missingProgram = plugin.SetupProgram{Name: "missing-documents-program", Install: "install the documents program"}

func (apl *fakeApl) SetupPrograms() []plugin.SetupProgram {
	return []plugin.SetupProgram{missingProgram}
}

func hostFor(t *testing.T, paths ...string) *plugin.Host {
	t.Helper()
	return hostWithConfiguration(t, `plugins = ["agent_plans"]`+"\n", []plugin.Plugin{&agentPlansPlugin{}}, paths)
}

func hostWithConfiguration(t *testing.T, topLevel string, plugins []plugin.Plugin, paths []string) *plugin.Host {
	t.Helper()
	quoted := make([]string, len(paths))
	for index, path := range paths {
		quoted[index] = fmt.Sprintf("%q", path)
	}
	text := topLevel + "[editor]\nname = \"Test Editor\"\ncommand = [\"test-editor\", \"--wait\"]\n[agent_plans]\nrepositories = [" + strings.Join(quoted, ", ") + "]\n"
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), plugins)
	if err != nil {
		t.Fatal(err)
	}
	return host
}

func startedModel(t *testing.T, paths ...string) *plugin.Model {
	t.Helper()
	model := hostFor(t, paths...).Model()
	plugintest.Resize(t, model, 160, 40)
	plugintest.Start(t, model)
	return model
}

func screenLines(model *plugin.Model) []string {
	return strings.Split(ansi.Strip(model.View()), "\n")
}

func lineWith(model *plugin.Model, text string) string {
	for _, line := range screenLines(model) {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

func lineIndex(model *plugin.Model, text string) int {
	for index, line := range screenLines(model) {
		if strings.Contains(line, text) {
			return index
		}
	}
	return -1
}

func TestRowsOfTwoCheckoutsAreMergedNewestFirstWithTheirRepositoryAndTags(t *testing.T) {
	apl := installFakeApl(t, false)
	storefront := apl.newCheckout(t, "storefront",
		doc{file: "plan/a.md", kind: "plan", title: "Storefront older plan", updated: "2026-11-01"},
		doc{file: "plan/b.md", kind: "plan", title: "Storefront newest plan", updated: "2026-11-12", tags: []string{"billing", "release"}})
	warehouse := apl.newCheckout(t, "warehouse",
		doc{file: "plan/c.md", kind: "plan", title: "Warehouse middle plan", updated: "2026-11-05"})

	model := startedModel(t, storefront, warehouse)

	newest, middle, oldest := lineIndex(model, "Storefront newest plan"), lineIndex(model, "Warehouse middle plan"), lineIndex(model, "Storefront older plan")
	if newest < 0 || !(newest < middle && middle < oldest) {
		t.Fatalf("positions newest %d, middle %d, oldest %d:\n%s", newest, middle, oldest, strings.Join(screenLines(model), "\n"))
	}
	if line := lineWith(model, "Warehouse middle plan"); !strings.Contains(line, "warehouse") {
		t.Fatalf("the row does not name its repository: %q", line)
	}
	if line := lineWith(model, "Storefront newest plan"); !strings.Contains(line, "billing, release") {
		t.Fatalf("the row does not list its tags: %q", line)
	}
}

func TestPullRequestCellShowsTheNumbersOfTheBodyAndCountsThoseBeyondThree(t *testing.T) {
	apl := installFakeApl(t, false)
	checkout := apl.newCheckout(t, "storefront",
		doc{file: "plan/many.md", kind: "plan", title: "Many pull requests", updated: "2026-11-12", body: "Landed in #40, #50, #30, #20 and #10."},
		doc{file: "plan/few.md", kind: "plan", title: "Two pull requests", updated: "2026-11-11", body: "See #7 and https://example.test/acme/storefront/pull/9."},
		doc{file: "plan/none.md", kind: "plan", title: "No pull requests", updated: "2026-11-10", body: "Nothing yet."})

	model := startedModel(t, checkout)

	if line := lineWith(model, "Many pull requests"); !strings.HasSuffix(strings.TrimSpace(line), "#50 #40 #30 +2") {
		t.Fatalf("line = %q", line)
	}
	if line := lineWith(model, "Two pull requests"); !strings.HasSuffix(strings.TrimSpace(line), "#9 #7") {
		t.Fatalf("line = %q", line)
	}
	if line := lineWith(model, "No pull requests"); strings.Contains(line, "#") {
		t.Fatalf("line = %q", line)
	}
}

func TestADocumentWhoseFileCannotBeReadKeepsItsRowWithoutPullRequests(t *testing.T) {
	apl := installFakeApl(t, false)
	checkout := apl.newCheckout(t, "storefront", doc{file: "plan/gone.md", kind: "plan", title: "Deleted since listing", updated: "2026-11-12", body: "#5"})
	if err := os.Remove(filepath.Join(checkout, ".apl", "plan", "gone.md")); err != nil {
		t.Fatal(err)
	}

	model := startedModel(t, checkout)

	if line := lineWith(model, "Deleted since listing"); line == "" || strings.Contains(line, "#") {
		t.Fatalf("line = %q", line)
	}
}

func TestTypeFacetStartsOnPlansOnlyAndShowsAnotherTypeOnceItIsSelected(t *testing.T) {
	apl := installFakeApl(t, false)
	checkout := apl.newCheckout(t, "storefront",
		doc{file: "plan/p.md", kind: "plan", title: "A plan", updated: "2026-11-12"},
		doc{file: "research/r.md", kind: "research", title: "A research note", updated: "2026-11-11"})
	model := startedModel(t, checkout)

	if lineWith(model, "A plan") == "" || lineWith(model, "A research note") != "" {
		t.Fatalf("only the plan should be shown:\n%s", strings.Join(screenLines(model), "\n"))
	}

	plugintest.Press(t, model, "f", "3", "esc")

	if lineWith(model, "A research note") == "" || lineWith(model, "A plan") == "" {
		t.Fatalf("both types should be shown:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestStatusFacetListsDocumentsWithoutAStatusAsNone(t *testing.T) {
	apl := installFakeApl(t, false)
	checkout := apl.newCheckout(t, "storefront",
		doc{file: "plan/p.md", kind: "plan", title: "A plan", status: "active", updated: "2026-11-12"},
		doc{file: "plan/q.md", kind: "plan", title: "Another plan", updated: "2026-11-11"})

	model := startedModel(t, checkout)

	summary := lineWith(model, "Status:")
	if !strings.Contains(summary, "● active") || !strings.Contains(summary, "● none") {
		t.Fatalf("summary = %q", summary)
	}
	if lineWith(model, "A plan") == "" || lineWith(model, "Another plan") == "" {
		t.Fatalf("both plans should be shown:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestLoadFailsWithAnErrorSayingAplIsNotInstalledWhenTheProgramIsMissing(t *testing.T) {
	installFakeApl(t, true)
	checkout := checkoutIn(t, t.TempDir(), "storefront")
	var printed strings.Builder

	err := hostFor(t, checkout).PrintOnce(&printed, 120)

	if err == nil || !strings.Contains(err.Error(), "apl is not installed") {
		t.Fatalf("error = %v", err)
	}
}

func TestLoadReturnsTheDocumentsOfCheckoutsThatWorkAndAnErrorNamingTheCheckoutThatFails(t *testing.T) {
	apl := installFakeApl(t, false)
	working := apl.newCheckout(t, "storefront", doc{file: "plan/a.md", kind: "plan", title: "A plan", updated: "2026-11-12"})
	broken := checkoutIn(t, t.TempDir(), "warehouse")
	apl.listErrors[broken] = errors.New("cannot read the output of apl ls")
	loaded, err := loadSettingsFor(t, working, broken)
	if err != nil {
		t.Fatal(err)
	}

	rows, err := loaded.load()

	if len(rows) != 1 || rows[0].(Row).Doc.Title != "A plan" {
		t.Errorf("rows = %+v", rows)
	}
	if err == nil || !strings.Contains(err.Error(), "warehouse") || strings.Contains(err.Error(), "storefront") {
		t.Errorf("err = %v", err)
	}
}

func letSharedListingsExpire(t *testing.T) {
	t.Helper()
	original := currentTime
	t.Cleanup(func() { currentTime = original })
	currentTime = func() time.Time { return original().Add(recentDocsLifetime) }
}

var gitLogArguments = []string{"git", "log", "--diff-filter=A", "--name-only", "--format=@%an%x00%ae%x00%H"}

func TestLoadListsTheDocumentsAndReadsTheGitLogInTheCheckoutsDirectories(t *testing.T) {
	apl := installFakeApl(t, false)
	checkout := apl.newCheckout(t, "storefront")

	startedModel(t, checkout)

	expected := []call{
		{directory: checkout, arguments: []string{"ls"}},
		{directory: checkout, arguments: []string{"types"}},
		{directory: filepath.Join(checkout, ".apl"), arguments: gitLogArguments},
	}
	if calls := apl.callsWithin(checkout); !reflect.DeepEqual(calls, expected) {
		t.Fatalf("calls = %v, expected %v", calls, expected)
	}
}

func TestARefreshDoesNotAskAplForTheTypesOfACheckoutAgain(t *testing.T) {
	apl := installFakeApl(t, false)
	model := startedModel(t, apl.newCheckout(t, "storefront", activePlan()))
	loadsBefore := apl.loadCount()
	letSharedListingsExpire(t)

	plugintest.Press(t, model, "r")

	if apl.loadCount() <= loadsBefore {
		t.Fatal("the refresh did not load again")
	}
	if typeCalls := apl.callsTo("types"); len(typeCalls) != 1 {
		t.Fatalf("apl types ran %d times, expected once", len(typeCalls))
	}
}

func (apl *fakeApl) callsWithin(path string) []call {
	apl.mutex.Lock()
	defer apl.mutex.Unlock()
	var within []call
	for _, received := range apl.calls {
		if received.directory == path || received.directory == filepath.Join(path, ".apl") {
			within = append(within, received)
		}
	}
	return within
}

func sharedConfiguration(repositories ...string) string {
	quoted := make([]string, len(repositories))
	for index, repository := range repositories {
		quoted[index] = fmt.Sprintf("%q", repository)
	}
	return fmt.Sprintf("plugins = [\"agent_plans\"]\nrepositories = [%s]\n[editor]\nname = \"Test Editor\"\ncommand = [\"test-editor\"]\n", strings.Join(quoted, ", "))
}

func TestSetupSaysWhichListedDirectoriesHaveNoDocumentsAndNothingAboutRepositoriesWithoutADirectory(t *testing.T) {
	apl := installFakeApl(t, false)
	used := plugintest.Clone(t, apl.newCheckout(t, "storefront"))
	bare := plugintest.Clone(t, filepath.Join(t.TempDir(), "warehouse"))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{
		used: {"origin": "git@example.test:acme/storefront"},
		bare: {"origin": "git@example.test:acme/warehouse"},
	})
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(sharedConfiguration(used, bare, "acme/billing")), 0o644); err != nil {
		t.Fatal(err)
	}
	var report strings.Builder

	problems, _ := plugin.WriteSetup(plugin.SetupStreams{Output: &report}, path, []plugin.Plugin{&agentPlansPlugin{}})

	for _, expected := range []string{"no .apl in " + bare + ",", "run `apl new plan <name>` there."} {
		if !strings.Contains(report.String(), expected) {
			t.Errorf("the report does not say %q:\n%s", expected, report.String())
		}
	}
	if problems || strings.Contains(report.String(), "billing") {
		t.Errorf("report:\n%s", report.String())
	}
}

func TestSetupKnowsTheProgramThatKeepsTheDocuments(t *testing.T) {
	installFakeApl(t, false)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(sharedConfiguration("acme/storefront")), 0o644); err != nil {
		t.Fatal(err)
	}
	var report strings.Builder

	plugin.WriteSetup(plugin.SetupStreams{Output: &report}, path, []plugin.Plugin{&agentPlansPlugin{}})

	if !strings.Contains(report.String(), missingProgram.Install) {
		t.Fatalf("report:\n%s", report.String())
	}
}

func TestTheBoardIsEmptyWithoutAnErrorWhenNoSharedRepositoryHasADirectory(t *testing.T) {
	installFakeApl(t, false)
	host, err := plugin.NewHost("config.toml", configtest.Load(t, sharedConfiguration("acme/storefront")), []plugin.Plugin{&agentPlansPlugin{}})
	if err != nil {
		t.Fatal(err)
	}
	var printed strings.Builder

	err = host.PrintOnce(&printed, 120)

	if err != nil || !strings.Contains(printed.String(), "Title") {
		t.Fatalf("printed = %q, error = %v", printed.String(), err)
	}
}

func TestParseAuthorsCreditsTheOldestCommitThatAddedAFile(t *testing.T) {
	log := gitEntry("Newer Author", "newer@example.test", "bbb", "plan/new.md", "plan/again.md") +
		gitEntry("Older Author", "older@example.test", "aaa", "plan/old.md", "plan/again.md")

	authors := parseAuthors(log)

	newer := commitAuthor{name: "Newer Author", email: "newer@example.test", commit: "bbb"}
	older := commitAuthor{name: "Older Author", email: "older@example.test", commit: "aaa"}
	expected := map[string]commitAuthor{"plan/new.md": newer, "plan/old.md": older, "plan/again.md": older}
	if !reflect.DeepEqual(authors, expected) {
		t.Fatalf("authors = %v, expected %v", authors, expected)
	}
}

func TestAuthorColumnShowsTheAccountNameWhenTheProviderMatchedTheEmailAndTheGitNameWhenItDidNot(t *testing.T) {
	apl := installFakeApl(t, false)
	matched := doc{file: "plan/matched.md", kind: "plan", title: "Matched plan", updated: "2026-11-12"}
	unmatched := doc{file: "plan/unmatched.md", kind: "plan", title: "Unmatched plan", updated: "2026-11-11"}
	checkout := apl.newCheckout(t, "storefront", matched, unmatched)
	apl.gitLog = gitEntry("Ada Lovelace", "ada@example.test", "aaa", matched.file) +
		gitEntry("Guest Visitor", "guest@example.test", "bbb", unmatched.file)
	apl.provider.loginByEmail["ada@example.test"] = "ada-l"

	model := startedModel(t, checkout)

	if line := lineWith(model, matched.title); !strings.Contains(line, "ada-l") || strings.Contains(line, "Ada Lovelace") {
		t.Fatalf("line = %q", line)
	}
	if line := lineWith(model, unmatched.title); !strings.Contains(line, "Guest Visitor") {
		t.Fatalf("line = %q", line)
	}
}

func TestARefreshDoesNotAskTheProviderAgainAboutEmailsItAnswered(t *testing.T) {
	apl := installFakeApl(t, false)
	matched := doc{file: "plan/matched.md", kind: "plan", title: "Matched plan", updated: "2026-11-12"}
	unmatched := doc{file: "plan/unmatched.md", kind: "plan", title: "Unmatched plan", updated: "2026-11-11"}
	checkout := apl.newCheckout(t, "storefront", matched, unmatched)
	apl.gitLog = gitEntry("Ada Lovelace", "ada@example.test", "aaa", matched.file) +
		gitEntry("Guest Visitor", "guest@example.test", "bbb", unmatched.file)
	apl.provider.loginByEmail["ada@example.test"] = "ada-l"
	model := startedModel(t, checkout)
	loadsBefore := apl.loadCount()
	letSharedListingsExpire(t)

	plugintest.Press(t, model, "r")

	if apl.loadCount() <= loadsBefore {
		t.Fatal("the refresh did not load again")
	}
	expected := [][]string{{"ada@example.test", "guest@example.test"}}
	if !reflect.DeepEqual(apl.provider.asked, expected) {
		t.Fatalf("provider asked about %v, expected %v", apl.provider.asked, expected)
	}
}

func TestAProviderErrorLeavesGitNamesAndDoesNotFailTheLoad(t *testing.T) {
	apl := installFakeApl(t, false)
	authored := doc{file: "plan/authored.md", kind: "plan", title: "Authored plan", updated: "2026-11-12"}
	checkout := apl.newCheckout(t, "storefront", authored)
	apl.gitLog = gitEntry("Ada Lovelace", "ada@example.test", "aaa", authored.file)
	apl.provider.err = errors.New("the forge is unreachable")

	model := startedModel(t, checkout)

	if line := lineWith(model, authored.title); !strings.Contains(line, "Ada Lovelace") {
		t.Fatalf("line = %q", line)
	}
}

func TestBoardStillLoadsDocumentsWithoutAuthorsWhenGitFails(t *testing.T) {
	apl := installFakeApl(t, false)
	authored := doc{file: "plan/authored.md", kind: "plan", title: "Authored plan", updated: "2026-11-12"}
	checkout := apl.newCheckout(t, "storefront", authored)
	apl.gitLog = gitEntry("Ada Lovelace", "ada@example.test", "aaa", authored.file)
	apl.gitError = errors.New("not a git repository")

	model := startedModel(t, checkout)

	if line := lineWith(model, authored.title); line == "" || strings.Contains(line, "Ada Lovelace") {
		t.Fatalf("line = %q", line)
	}
}
