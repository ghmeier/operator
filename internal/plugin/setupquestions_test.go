package plugin_test

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

type offeredPlugin struct {
	name        string
	description plugin.Description
	tables      []string
}

func (offered offeredPlugin) Name() string                    { return offered.name }
func (offered offeredPlugin) Flags(*flag.FlagSet)             {}
func (offered offeredPlugin) ProviderTables() []string        { return offered.tables }
func (offered offeredPlugin) Description() plugin.Description { return offered.description }

func (offered offeredPlugin) Setup(host *plugin.Host) error {
	for _, table := range offered.tables {
		if err := host.Section(table, &map[string]any{}); err != nil {
			return err
		}
	}
	return nil
}

var (
	starterPlugin = offeredPlugin{name: "pull_requests", description: plugin.Description{Adds: "fruit", ReadsRepositories: true}, tables: []string{"pull_requests", "github"}}
	vegetables    = offeredPlugin{name: "vegetables", description: plugin.Description{Adds: "vegetables", UsesToolServer: true}}
	sample        = offeredPlugin{name: "sample", description: plugin.Description{Adds: "samples", Example: true}}
)

const referenceStart = "Every setting"

const existingText = "# mine\nplugins = [\"pull_requests\"]\nrepositories = [\"acme/storefront\"]\n"

func existingConfiguration(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func newConfigurationPath(t *testing.T) string {
	return filepath.Join(t.TempDir(), "opr", "config.toml")
}

const (
	pluginsQuestion      = "What should opr show?"
	repositoriesQuestion = "Which repositories should opr use?"
	firstQuestion        = "Add a repository?"
	anotherQuestion      = "Add another repository?"
	repositoryQuestion   = "Add a repository:"
	writeQuestion        = "Write this to "
)

func answering(t *testing.T, answers ...plugintest.SetupAnswer) *plugintest.SetupQuestions {
	return plugintest.AnswerSetup(t, answers...)
}

func keepTicked() plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: pluginsQuestion}
}

func tick(names ...string) plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: pluginsQuestion, Answer: append([]string{}, names...)}
}

func keepListed() plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: repositoriesQuestion}
}

func tickRepositories(written ...string) plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: repositoriesQuestion, Answer: append([]string{}, written...)}
}

func addFirst() plugintest.SetupAnswer { return plugintest.SetupAnswer{Question: firstQuestion} }

func addAnother() plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: anotherQuestion, Answer: true}
}

func noMore() plugintest.SetupAnswer { return plugintest.SetupAnswer{Question: anotherQuestion} }

func add(typed string) plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: repositoryQuestion, Answer: typed}
}

func goOn() plugintest.SetupAnswer { return add("") }

func write(accepted bool) plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: writeQuestion, Answer: accepted}
}

func answer(t *testing.T, path string, questions *plugintest.SetupQuestions, offered ...plugin.Plugin) (string, bool) {
	t.Helper()
	var output strings.Builder
	problems, _ := plugin.WriteSetup(plugin.SetupStreams{Output: &output, ErrorOutput: &output, Questions: questions}, path, offered)
	return output.String(), problems
}

func textOf(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func loaded(t *testing.T, path string) *config.File {
	t.Helper()
	file, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func writtenRepositories(file *config.File) []string {
	var written []string
	for _, entry := range file.Repositories {
		written = append(written, entry.Written())
	}
	return written
}

func isolatedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(home)
	return home
}

func cloneInHome(t *testing.T, name, repository string) (home, directory string) {
	t.Helper()
	home = isolatedHome(t)
	directory = plugintest.Clone(t, filepath.Join(home, name))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: {"origin": "git@example.test:" + repository}})
	return home, directory
}

func TestSetupQuestionsWriteTheAnswersIntoANewFile(t *testing.T) {
	_, directory := cloneInHome(t, "storefront", "acme/storefront")
	path := newConfigurationPath(t)

	output, problems := answer(t, path, answering(t, tick(starterPlugin.name, vegetables.name), addFirst(), add(directory), addAnother(), add("acme/reports"), noMore(), write(true)), starterPlugin, vegetables)

	file := loaded(t, path)
	if problems || !slices.Equal(file.Plugins, []string{starterPlugin.name, vegetables.name}) || !slices.Equal(writtenRepositories(file), []string{"~/storefront", "acme/reports"}) || file.MCP.Address == "" {
		t.Fatalf("plugins = %v, repositories = %v, address = %q, output:\n%s", file.Plugins, writtenRepositories(file), file.MCP.Address, output)
	}
	if strings.Contains(output, config.PlaceholderRepository) {
		t.Fatalf("output:\n%s", output)
	}
}

func TestSetupQuestionsSayThatTheExampleRepositoryGoes(t *testing.T) {
	isolatedHome(t)
	cases := map[string]struct {
		text    string
		answers []plugintest.SetupAnswer
	}{
		"alone, with no plugin that reads it": {config.Starter(), []plugintest.SetupAnswer{tick()}},
		"beside another entry":                {"repositories = [\"" + config.PlaceholderRepository + "\", \"acme/reports\"]\n", []plugintest.SetupAnswer{tick(starterPlugin.name), keepListed(), noMore()}},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			path := existingConfiguration(t, test.text)

			output, _ := answer(t, path, answering(t, append(test.answers, write(true))...), starterPlugin)

			if !strings.Contains(output, "Remove the example repository: "+config.PlaceholderRepository) || slices.Contains(writtenRepositories(loaded(t, path)), config.PlaceholderRepository) {
				t.Fatalf("file:\n%s\noutput:\n%s", textOf(t, path), output)
			}
		})
	}
}

func TestSetupQuestionsLeaveAFileAloneAndAskNothingToWriteWhenEveryAnswerIsTheDefault(t *testing.T) {
	isolatedHome(t)
	path := existingConfiguration(t, existingText)

	output, _ := answer(t, path, answering(t, keepTicked(), keepListed(), noMore()), starterPlugin, vegetables)

	if textOf(t, path) != existingText {
		t.Fatalf("file:\n%s\noutput:\n%s", textOf(t, path), output)
	}
}

func TestSetupQuestionsWriteNothingWhenTheChangesAreNotAccepted(t *testing.T) {
	isolatedHome(t)
	existing := existingConfiguration(t, existingText)
	missing := newConfigurationPath(t)
	both := tick(starterPlugin.name, vegetables.name)

	answer(t, existing, answering(t, both, keepListed(), noMore(), write(false)), starterPlugin, vegetables)
	output, problems := answer(t, missing, answering(t, both, addFirst(), goOn(), write(false)), starterPlugin, vegetables)

	if textOf(t, existing) != existingText {
		t.Fatalf("the file changed:\n%s", textOf(t, existing))
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) || problems || !strings.HasSuffix(output, "Nothing was written.\n") {
		t.Fatalf("problems = %v, stat error = %v, output:\n%s", problems, err, output)
	}
}

func TestSetupQuestionsWriteNothingWhenOneIsInterrupted(t *testing.T) {
	isolatedHome(t)
	interrupt := func(answer plugintest.SetupAnswer) plugintest.SetupAnswer {
		answer.Answer = plugin.ErrSetupInterrupted
		return answer
	}
	both := tick(starterPlugin.name, vegetables.name)
	cases := map[string][]plugintest.SetupAnswer{
		"the plugins":      {interrupt(both)},
		"a repository":     {both, addFirst(), interrupt(goOn())},
		"writing the file": {both, addFirst(), goOn(), interrupt(write(true))},
	}

	for name, answers := range cases {
		t.Run(name, func(t *testing.T) {
			path := newConfigurationPath(t)
			var output strings.Builder
			streams := plugin.SetupStreams{Output: &output, ErrorOutput: &output, Questions: answering(t, answers...)}

			_, interrupted := plugin.WriteSetup(streams, path, []plugin.Plugin{starterPlugin, vegetables})

			if _, err := os.Stat(path); !interrupted || !os.IsNotExist(err) || strings.Contains(output.String(), referenceStart) {
				t.Fatalf("interrupted = %v, stat error = %v, output:\n%s", interrupted, err, output.String())
			}
		})
	}
}

func TestSetupQuestionsKeepTheOrderOfThePluginsAndLeaveOnOnesTheyDoNotOffer(t *testing.T) {
	isolatedHome(t)
	path := existingConfiguration(t, "plugins = [\"sample\", \"pull_requests\"]\n")

	questions := answering(t, tick(starterPlugin.name, vegetables.name), addFirst(), goOn(), write(true))

	output, _ := answer(t, path, questions, starterPlugin, vegetables, sample)

	expected := []string{sample.name, starterPlugin.name, vegetables.name}
	offered := []plugin.SetupOption{
		{Value: starterPlugin.name, Label: starterPlugin.name + "   " + starterPlugin.description.Adds},
		{Value: vegetables.name, Label: vegetables.name + "      " + vegetables.description.Adds},
	}
	if !slices.Equal(loaded(t, path).Plugins, expected) || !slices.Equal(questions.Offered, offered) || !slices.Equal(questions.Ticked, []string{starterPlugin.name}) {
		t.Fatalf("plugins = %v, offered = %q, ticked = %v, output:\n%s", loaded(t, path).Plugins, questions.Offered, questions.Ticked, output)
	}
}

func TestSetupQuestionsDoNotAddARepositoryThatCannotBeUsedOrIsListed(t *testing.T) {
	isolatedHome(t)
	missing := filepath.Join(t.TempDir(), "missing")
	cases := map[string]struct {
		typed    string
		expected string
	}{
		"no such directory":              {missing, "there is no such directory. Type the directory of a clone"},
		"neither a name nor a directory": {"storefront", "Type owner/name, or a directory"},
		"listed under another spelling":  {"ACME/STOREFRONT", "is listed already"},
		"a page inside a repository":     {"https://example.test/acme/reports/pull/5", "does not name a repository"},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			path := existingConfiguration(t, existingText)

			questions := answering(t, keepTicked(), keepListed(), addAnother(), add(test.typed), goOn())

			output, _ := answer(t, path, questions, starterPlugin)

			if textOf(t, path) != existingText || len(questions.Rejections) != 1 || !strings.Contains(questions.Rejections[0], test.expected) {
				t.Fatalf("expected %q, rejections = %q, file:\n%s\noutput:\n%s", test.expected, questions.Rejections, textOf(t, path), output)
			}
		})
	}
}

func TestSetupQuestionsReadARelativeDirectoryFromTheWorkingDirectory(t *testing.T) {
	home, _ := cloneInHome(t, "storefront", "acme/billing")
	t.Chdir(home)
	path := existingConfiguration(t, existingText)

	output, _ := answer(t, path, answering(t, keepTicked(), keepListed(), addAnother(), add("./storefront"), noMore(), write(true)), starterPlugin)

	expected := []string{"~/storefront", "acme/storefront"}
	if !slices.Equal(writtenRepositories(loaded(t, path)), expected) {
		t.Fatalf("repositories = %v, expected %v, output:\n%s", writtenRepositories(loaded(t, path)), expected, output)
	}
}

func TestSetupQuestionsKeepALinkedFileALinkWithItsMode(t *testing.T) {
	isolatedHome(t)
	target := existingConfiguration(t, existingText)
	if err := os.Chmod(target, 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "config.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	answer(t, link, answering(t, keepTicked(), keepListed(), addAnother(), add("acme/reports"), noMore(), write(true)), starterPlugin)

	pointed, linkErr := os.Readlink(link)
	info, err := os.Stat(target)
	if linkErr != nil || err != nil || pointed != target || info.Mode().Perm() != 0o640 || !strings.Contains(textOf(t, target), "acme/reports") {
		t.Fatalf("link = %q (%v), mode = %v (%v), file:\n%s", pointed, linkErr, info.Mode(), err, textOf(t, target))
	}
}

func TestSetupQuestionsLeaveAFileThatChangedWhileTheyWereAsked(t *testing.T) {
	isolatedHome(t)
	const changed = "# edited elsewhere\n"
	cases := map[string]struct {
		path         string
		repositories []plugintest.SetupAnswer
	}{
		"existing": {existingConfiguration(t, existingText), []plugintest.SetupAnswer{keepListed(), addAnother()}},
		"new":      {newConfigurationPath(t), []plugintest.SetupAnswer{addFirst()}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			path := test.path
			writeAfterEditingElsewhere := write(true)
			writeAfterEditingElsewhere.Before = func() {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			answers := append([]plugintest.SetupAnswer{keepTicked()}, test.repositories...)
			answers = append(answers, add("acme/reports"), noMore(), writeAfterEditingElsewhere)

			output, problems := answer(t, path, answering(t, answers...), starterPlugin)

			if textOf(t, path) != changed || !problems || !strings.Contains(output, "Run opr --setup again") {
				t.Fatalf("problems = %v, file:\n%s\noutput:\n%s", problems, textOf(t, path), output)
			}
		})
	}
}

func TestSetupQuestionsSayWhatToChangeByHandWhenTheFileCannotBeEdited(t *testing.T) {
	isolatedHome(t)
	const text = "mcp = {}\n"
	path := existingConfiguration(t, text)

	output, _ := answer(t, path, answering(t, tick(starterPlugin.name, vegetables.name), addFirst(), goOn()), starterPlugin, vegetables)

	if textOf(t, path) != text || !strings.Contains(output, "Could not edit "+path+" safely") || !strings.Contains(output, `make plugins read: plugins = ["pull_requests", "vegetables"]`) {
		t.Fatalf("file:\n%s\noutput:\n%s", textOf(t, path), output)
	}
}

func TestSetupQuestionsDoNotReplaceAReadOnlyFileAndNameIt(t *testing.T) {
	isolatedHome(t)
	target := existingConfiguration(t, existingText)
	if err := os.Chmod(target, 0o400); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "config.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	output, _ := answer(t, link, answering(t, keepTicked(), keepListed(), addAnother(), add("acme/reports"), noMore()), starterPlugin)

	resolved, err := filepath.EvalSymlinks(target)
	if err != nil || textOf(t, target) != existingText || !strings.Contains(output, resolved+" cannot be written: it is read-only") || !strings.Contains(output, `repositories = ["acme/storefront", "acme/reports"]`) {
		t.Fatalf("error = %v, file:\n%s\noutput:\n%s", err, textOf(t, target), output)
	}
}

func TestSetupNamesTheTargetOfALinkToAFileThatDoesNotExist(t *testing.T) {
	target := filepath.Join(t.TempDir(), "dotfiles", "config.toml")
	link := filepath.Join(t.TempDir(), "config.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	output, problems := answer(t, link, answering(t), starterPlugin)

	if !problems || !strings.Contains(output, "is a link to "+target+", which does not exist") {
		t.Fatalf("problems = %v, output:\n%s", problems, output)
	}
}

func TestSetupQuestionsReadARepositoryInTheFormsItIsPasted(t *testing.T) {
	home := isolatedHome(t)
	spaced := plugintest.Clone(t, filepath.Join(home, "my store"))
	relative := plugintest.Clone(t, filepath.Join(home, "git", "fork"))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{
		spaced:   {"origin": "git@example.test:acme/spaced"},
		relative: {"origin": "git@example.test:acme/fork"},
	})
	cases := map[string]struct {
		typed    string
		expected string
	}{
		"in quotes":                      {"'" + spaced + "'", "~/my store"},
		"with a trailing slash":          {relative + "/", "~/git/fork"},
		"with an escaped space":          {home + `/my\ store `, "~/my store"},
		"a web address":                  {"https://example.test/acme/reports/", "acme/reports"},
		"an address without a scheme":    {"github.com/acme/reports", "acme/reports"},
		"an address with a page anchor":  {"https://github.com/acme/reports?tab=readme#setup", "acme/reports"},
		"an ssh address":                 {"git@example.test:acme/reports.git", "acme/reports"},
		"a relative clone like a name":   {"git/fork", "~/git/fork"},
		"a name that is not a directory": {"git/other", "git/other"},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			path := existingConfiguration(t, "repositories = []\n")

			output, _ := answer(t, path, answering(t, keepTicked(), keepListed(), addAnother(), add(test.typed), noMore(), write(true)), starterPlugin)

			if !slices.Equal(writtenRepositories(loaded(t, path)), []string{test.expected}) {
				t.Fatalf("repositories = %v, expected %q, output:\n%s", writtenRepositories(loaded(t, path)), test.expected, output)
			}
		})
	}
}

func TestSetupQuestionsReplaceAListedNameByItsClone(t *testing.T) {
	_, directory := cloneInHome(t, "copy", "Acme/Storefront")
	cases := map[string]struct {
		text    string
		answers []plugintest.SetupAnswer
	}{
		"listed in the file":   {existingText, []plugintest.SetupAnswer{keepListed(), addAnother(), add(directory)}},
		"added just before it": {"repositories = []\n", []plugintest.SetupAnswer{addFirst(), add("acme/storefront"), addAnother(), add(directory)}},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			path := existingConfiguration(t, test.text)

			answers := append([]plugintest.SetupAnswer{keepTicked()}, test.answers...)
			answers = append(answers, noMore(), write(true))

			output, _ := answer(t, path, answering(t, answers...), starterPlugin)

			if !slices.Equal(writtenRepositories(loaded(t, path)), []string{"~/copy"}) {
				t.Fatalf("repositories = %v, output:\n%s", writtenRepositories(loaded(t, path)), output)
			}
		})
	}
}

func TestSetupQuestionsOfferTheMainClonesBesideTheListedOnes(t *testing.T) {
	home := isolatedHome(t)
	clones := filepath.Join(home, "git")
	listed := plugintest.Clone(t, filepath.Join(clones, "storefront"))
	neighbor := plugintest.Clone(t, filepath.Join(clones, "reports"))
	secondOfListed := plugintest.Clone(t, filepath.Join(clones, "storefront-copy"))
	secondOfNeighbor := plugintest.Clone(t, filepath.Join(clones, "reports-copy"))
	hidden := plugintest.Clone(t, filepath.Join(clones, ".cache"))
	worktree := filepath.Join(clones, "billing-worktree")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: elsewhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	remote := func(repository string) map[string]string {
		return map[string]string{"origin": "git@example.test:" + repository}
	}
	plugintest.ReplaceRemotes(t, map[string]map[string]string{
		listed:           remote("acme/storefront"),
		neighbor:         remote("acme/reports"),
		secondOfListed:   remote("acme/storefront"),
		secondOfNeighbor: remote("acme/reports"),
		hidden:           remote("acme/cache"),
		worktree:         remote("acme/billing"),
	})
	path := existingConfiguration(t, "repositories = [\"~/git/storefront\"]\n")

	questions := answering(t, keepTicked(), keepListed(), noMore())

	output, _ := answer(t, path, questions, starterPlugin)

	var offered []string
	for _, option := range questions.Offered {
		offered = append(offered, option.Value)
	}
	expected := []string{"~/git/storefront", "~/git/reports"}
	if !slices.Equal(offered, expected) || !slices.Equal(questions.Ticked, expected[:1]) {
		t.Fatalf("offered = %v, ticked = %v, output:\n%s", offered, questions.Ticked, output)
	}
}

func TestSetupQuestionsRemoveOnlyTheEntryThatIsUnticked(t *testing.T) {
	home := isolatedHome(t)
	directory := plugintest.Clone(t, filepath.Join(home, "git", "three"))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: {
		"origin":  "git@example.test:acme/three",
		"company": "git@example.test:company/three",
	}})
	const head = "# mine\nplugins = [\"pull_requests\"]\nrepositories = [\n"
	const tail = "]\nimages = \"off\"\n"
	const plain = "  \"~/git/three\",\n"
	const table = "  { path = \"~/git/three\", remote = \"company\" },\n"
	cases := map[string]struct {
		text     string
		ticked   string
		expected string
		removed  string
	}{
		"a name":                         {head + "  \"acme/reports\", # weekly\n  \"acme/storefront\",\n" + tail, "acme/reports", head + "  \"acme/reports\", # weekly\n" + tail, "acme/storefront"},
		"a clone with a named remote":    {head + table + plain + tail, "~/git/three", head + plain + tail, "~/git/three (remote company)"},
		"a clone without a named remote": {head + table + plain + tail, `{ path = "~/git/three", remote = "company" }`, head + table + tail, "~/git/three"},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			path := existingConfiguration(t, test.text)

			output, _ := answer(t, path, answering(t, keepTicked(), tickRepositories(test.ticked), noMore(), write(true)), starterPlugin)

			if textOf(t, path) != test.expected || !strings.Contains(output, "Remove repositories: "+test.removed+"\n") {
				t.Fatalf("file:\n%s\noutput:\n%s", textOf(t, path), output)
			}
		})
	}
}

func TestSetupQuestionsWriteARepositoryAsItIsTyped(t *testing.T) {
	home, directory := cloneInHome(t, "copy", "acme/storefront")
	neighbor := plugintest.Clone(t, filepath.Join(home, "git", "reports"))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{
		directory: {"origin": "git@example.test:acme/storefront"},
		neighbor:  {"origin": "git@example.test:acme/reports"},
	})
	const listedClone = "repositories = [\n  { path = \"~/copy\", remote = \"origin\" },\n]\n"
	cases := map[string]struct {
		text     string
		ticked   []string
		typed    string
		expected []string
		written  bool
	}{
		"an unticked entry as it is written":   {existingText, nil, "acme/storefront", []string{"acme/storefront"}, false},
		"an unticked entry in other letters":   {existingText, nil, "ACME/Storefront", []string{"ACME/Storefront"}, true},
		"an unticked name by its clone":        {existingText, nil, directory, []string{"~/copy"}, true},
		"an unticked clone by its name":        {listedClone, nil, "acme/storefront", []string{"acme/storefront"}, true},
		"an offered clone that was not ticked": {existingText, []string{"acme/storefront"}, "acme/reports", []string{"acme/reports", "acme/storefront"}, true},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			path := existingConfiguration(t, test.text)

			answers := []plugintest.SetupAnswer{keepTicked(), tickRepositories(test.ticked...), addAnother(), add(test.typed), noMore()}
			if test.written {
				answers = append(answers, write(true))
			}

			output, _ := answer(t, path, answering(t, answers...), starterPlugin)

			if !slices.Equal(writtenRepositories(loaded(t, path)), test.expected) {
				t.Fatalf("repositories = %v, expected %v, output:\n%s", writtenRepositories(loaded(t, path)), test.expected, output)
			}
		})
	}
}

func TestSetupQuestionsGiveTheLineForACloneWithOnlyOtherRemotes(t *testing.T) {
	directory := plugintest.Clone(t, filepath.Join(t.TempDir(), "storefront"))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: {"company": "git@example.test:acme/storefront"}})
	isolatedHome(t)
	path := existingConfiguration(t, existingText)

	questions := answering(t, keepTicked(), keepListed(), addAnother(), add(directory), goOn())

	answer(t, path, questions, starterPlugin)

	rejected := strings.Join(questions.Rejections, "\n")
	expected := `add this line to repositories in the file: { path = "` + directory + `", remote = "company" },`
	if !strings.Contains(rejected, expected) || strings.Contains(rejected, "take it out") {
		t.Fatalf("expected %q in:\n%s", expected, rejected)
	}
}

func TestSetupQuestionsSayBeforeWritingThatAPluginHasNoRepositoryToShow(t *testing.T) {
	isolatedHome(t)
	none := []plugintest.SetupAnswer{addFirst(), goOn()}
	cases := map[string]struct {
		text    string
		answers []plugintest.SetupAnswer
		noted   bool
	}{
		"none listed":        {"plugins = []\n", none, true},
		"every one unticked": {"plugins = []\nrepositories = [\"acme/storefront\"]\n", []plugintest.SetupAnswer{tickRepositories(), noMore()}, true},
		"the plugin has own": {"plugins = []\n[github]\nrepositories = [\"acme/reports\"]\n", none, false},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			path := existingConfiguration(t, test.text)

			var output strings.Builder
			beforeWriting := ""
			declineWriting := write(false)
			declineWriting.Before = func() { beforeWriting = output.String() }
			answers := append([]plugintest.SetupAnswer{tick(starterPlugin.name)}, test.answers...)
			streams := plugin.SetupStreams{Output: &output, ErrorOutput: &output, Questions: answering(t, append(answers, declineWriting)...)}

			plugin.WriteSetup(streams, path, []plugin.Plugin{starterPlugin})

			if strings.Contains(beforeWriting, "so pull_requests has nothing to show") != test.noted {
				t.Fatalf("output:\n%s", output.String())
			}
		})
	}
}

func TestSetupQuestionsSayThatNothingTickedShowsNothing(t *testing.T) {
	isolatedHome(t)
	path := existingConfiguration(t, existingText)

	output, _ := answer(t, path, answering(t, tick(), write(false)), starterPlugin)

	if !strings.Contains(output, "opr will have nothing to show") {
		t.Fatalf("output:\n%s", output)
	}
}

type advisingOfferedPlugin struct {
	offeredPlugin
	advice plugin.Finding
}

func (advising advisingOfferedPlugin) Advice() []plugin.Finding {
	return []plugin.Finding{advising.advice}
}

func TestSetupQuestionsAreNotFollowedBySuggestionsToTurnOnPlugins(t *testing.T) {
	isolatedHome(t)
	advising := advisingOfferedPlugin{offeredPlugin: vegetables, advice: plugin.Finding{Severity: plugin.Suggestion, Text: "vegetables are ripe"}}
	path := existingConfiguration(t, existingText)

	output, _ := answer(t, path, answering(t, keepTicked(), keepListed(), noMore()), starterPlugin, advising)

	if strings.Contains(output, advising.advice.Text) || strings.Contains(output, "Plugins that are off") || !strings.Contains(output, "Every setting") {
		t.Fatalf("output:\n%s", output)
	}
}
