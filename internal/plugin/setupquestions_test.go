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
	pluginsQuestion    = "What should opr show?"
	repositoryQuestion = "Add a repository:"
	writeQuestion      = "Write this to "
)

type setupAnswers = *plugintest.SetupQuestions[plugin.SetupOption]

func answering(t *testing.T, answers ...plugintest.SetupAnswer) setupAnswers {
	return plugintest.AnswerSetup[plugin.SetupOption](t, answers...)
}

func keepTicked() plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: pluginsQuestion}
}

func tick(names ...string) plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: pluginsQuestion, Answer: append([]string{}, names...)}
}

func add(typed string) plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: repositoryQuestion, Answer: typed}
}

func goOn() plugintest.SetupAnswer { return add("") }

func write(accepted bool) plugintest.SetupAnswer {
	return plugintest.SetupAnswer{Question: writeQuestion, Answer: accepted}
}

func answer(t *testing.T, path string, questions setupAnswers, offered ...plugin.Plugin) (string, bool) {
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

func cloneInHome(t *testing.T, name, repository string) (home, directory string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	directory = plugintest.Clone(t, filepath.Join(home, name))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: {"origin": "git@example.test:" + repository}})
	return home, directory
}

func TestSetupQuestionsWriteTheAnswersIntoANewFile(t *testing.T) {
	_, directory := cloneInHome(t, "storefront", "acme/storefront")
	path := newConfigurationPath(t)

	output, problems := answer(t, path, answering(t, tick(starterPlugin.name, vegetables.name), add(directory), add("acme/reports"), goOn(), write(true)), starterPlugin, vegetables)

	file := loaded(t, path)
	if problems || !slices.Equal(file.Plugins, []string{starterPlugin.name, vegetables.name}) || !slices.Equal(writtenRepositories(file), []string{"~/storefront", "acme/reports"}) || file.MCP.Address == "" {
		t.Fatalf("plugins = %v, repositories = %v, address = %q, output:\n%s", file.Plugins, writtenRepositories(file), file.MCP.Address, output)
	}
	if strings.Contains(output, config.PlaceholderRepository) {
		t.Fatalf("output:\n%s", output)
	}
}

func TestSetupQuestionsSayThatTheExampleRepositoryGoes(t *testing.T) {
	path := existingConfiguration(t, config.Starter())

	output, _ := answer(t, path, answering(t, tick(), write(false)), starterPlugin, vegetables)

	if !strings.Contains(output, "Remove the example repository: "+config.PlaceholderRepository) {
		t.Fatalf("output:\n%s", output)
	}
}

func TestSetupQuestionsLeaveAFileAloneAndAskNothingToWriteWhenEveryAnswerIsTheDefault(t *testing.T) {
	path := existingConfiguration(t, existingText)

	output, _ := answer(t, path, answering(t, keepTicked(), goOn()), starterPlugin, vegetables)

	if textOf(t, path) != existingText {
		t.Fatalf("file:\n%s\noutput:\n%s", textOf(t, path), output)
	}
}

func TestSetupQuestionsWriteNothingWhenTheChangesAreNotAccepted(t *testing.T) {
	existing := existingConfiguration(t, existingText)
	missing := newConfigurationPath(t)
	declined := func() setupAnswers {
		return answering(t, tick(starterPlugin.name, vegetables.name), goOn(), write(false))
	}

	answer(t, existing, declined(), starterPlugin, vegetables)
	output, problems := answer(t, missing, declined(), starterPlugin, vegetables)

	if textOf(t, existing) != existingText {
		t.Fatalf("the file changed:\n%s", textOf(t, existing))
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) || problems || !strings.HasSuffix(output, "Nothing was written.\n") {
		t.Fatalf("problems = %v, stat error = %v, output:\n%s", problems, err, output)
	}
}

func TestSetupQuestionsWriteNothingWhenOneIsInterrupted(t *testing.T) {
	interrupt := func(answer plugintest.SetupAnswer) plugintest.SetupAnswer {
		answer.Answer = plugin.ErrSetupInterrupted
		return answer
	}
	both := tick(starterPlugin.name, vegetables.name)
	cases := map[string][]plugintest.SetupAnswer{
		"the plugins":      {interrupt(both)},
		"a repository":     {both, interrupt(goOn())},
		"writing the file": {both, goOn(), interrupt(write(true))},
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
	path := existingConfiguration(t, "plugins = [\"sample\", \"pull_requests\"]\n")

	questions := answering(t, tick(starterPlugin.name, vegetables.name), goOn(), write(true))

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

			questions := answering(t, keepTicked(), add(test.typed), goOn())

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

	output, _ := answer(t, path, answering(t, keepTicked(), add("./storefront"), goOn(), write(true)), starterPlugin)

	expected := []string{"~/storefront", "acme/storefront"}
	if !slices.Equal(writtenRepositories(loaded(t, path)), expected) {
		t.Fatalf("repositories = %v, expected %v, output:\n%s", writtenRepositories(loaded(t, path)), expected, output)
	}
}

func TestSetupQuestionsKeepALinkedFileALinkWithItsMode(t *testing.T) {
	target := existingConfiguration(t, existingText)
	if err := os.Chmod(target, 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "config.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	answer(t, link, answering(t, keepTicked(), add("acme/reports"), goOn(), write(true)), starterPlugin)

	pointed, linkErr := os.Readlink(link)
	info, err := os.Stat(target)
	if linkErr != nil || err != nil || pointed != target || info.Mode().Perm() != 0o640 || !strings.Contains(textOf(t, target), "acme/reports") {
		t.Fatalf("link = %q (%v), mode = %v (%v), file:\n%s", pointed, linkErr, info.Mode(), err, textOf(t, target))
	}
}

func TestSetupQuestionsLeaveAFileThatChangedWhileTheyWereAsked(t *testing.T) {
	const changed = "# edited elsewhere\n"
	for name, path := range map[string]string{"existing": existingConfiguration(t, existingText), "new": newConfigurationPath(t)} {
		t.Run(name, func(t *testing.T) {
			writeAfterEditingElsewhere := write(true)
			writeAfterEditingElsewhere.Before = func() {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			output, problems := answer(t, path, answering(t, keepTicked(), add("acme/reports"), goOn(), writeAfterEditingElsewhere), starterPlugin)

			if textOf(t, path) != changed || !problems || !strings.Contains(output, "Run opr --setup again") {
				t.Fatalf("problems = %v, file:\n%s\noutput:\n%s", problems, textOf(t, path), output)
			}
		})
	}
}

func TestSetupQuestionsSayWhatToChangeByHandWhenTheFileCannotBeEdited(t *testing.T) {
	const text = "mcp = {}\n"
	path := existingConfiguration(t, text)

	output, _ := answer(t, path, answering(t, tick(starterPlugin.name, vegetables.name), goOn()), starterPlugin, vegetables)

	if textOf(t, path) != text || !strings.Contains(output, "Could not edit "+path+" safely") || !strings.Contains(output, `make plugins read: plugins = ["pull_requests", "vegetables"]`) {
		t.Fatalf("file:\n%s\noutput:\n%s", textOf(t, path), output)
	}
}

func TestSetupQuestionsDoNotReplaceAReadOnlyFileAndNameIt(t *testing.T) {
	target := existingConfiguration(t, existingText)
	if err := os.Chmod(target, 0o400); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "config.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	output, _ := answer(t, link, answering(t, keepTicked(), add("acme/reports"), goOn()), starterPlugin)

	resolved, err := filepath.EvalSymlinks(target)
	if err != nil || textOf(t, target) != existingText || !strings.Contains(output, resolved+" cannot be written: it is read-only") || !strings.Contains(output, `Add "acme/reports"`) {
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
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(home)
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

			output, _ := answer(t, path, answering(t, keepTicked(), add(test.typed), goOn(), write(true)), starterPlugin)

			if !slices.Equal(writtenRepositories(loaded(t, path)), []string{test.expected}) {
				t.Fatalf("repositories = %v, expected %q, output:\n%s", writtenRepositories(loaded(t, path)), test.expected, output)
			}
		})
	}
}

func TestSetupQuestionsReplaceAListedNameByItsClone(t *testing.T) {
	_, directory := cloneInHome(t, "copy", "Acme/Storefront")
	cases := map[string]struct {
		text  string
		typed []string
	}{
		"listed in the file":   {existingText, []string{directory}},
		"added just before it": {"repositories = []\n", []string{"acme/storefront", directory}},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			path := existingConfiguration(t, test.text)

			answers := []plugintest.SetupAnswer{keepTicked()}
			for _, typed := range test.typed {
				answers = append(answers, add(typed))
			}
			answers = append(answers, goOn(), write(true))

			output, _ := answer(t, path, answering(t, answers...), starterPlugin)

			if !slices.Equal(writtenRepositories(loaded(t, path)), []string{"~/copy"}) {
				t.Fatalf("repositories = %v, output:\n%s", writtenRepositories(loaded(t, path)), output)
			}
		})
	}
}

func TestSetupQuestionsGiveTheLineForACloneWithOnlyOtherRemotes(t *testing.T) {
	directory := plugintest.Clone(t, filepath.Join(t.TempDir(), "storefront"))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: {"company": "git@example.test:acme/storefront"}})
	t.Setenv("HOME", t.TempDir())
	path := existingConfiguration(t, existingText)

	questions := answering(t, keepTicked(), add(directory), goOn())

	answer(t, path, questions, starterPlugin)

	rejected := strings.Join(questions.Rejections, "\n")
	expected := `add this line to repositories in the file: { path = "` + directory + `", remote = "company" },`
	if !strings.Contains(rejected, expected) || strings.Contains(rejected, "take it out") {
		t.Fatalf("expected %q in:\n%s", expected, rejected)
	}
}

func TestSetupQuestionsSayBeforeWritingThatAPluginHasNoRepositoryToShow(t *testing.T) {
	cases := map[string]struct {
		text  string
		noted bool
	}{
		"none listed":        {"plugins = []\n", true},
		"the plugin has own": {"plugins = []\n[github]\nrepositories = [\"acme/reports\"]\n", false},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			path := existingConfiguration(t, test.text)

			var output strings.Builder
			beforeWriting := ""
			declineWriting := write(false)
			declineWriting.Before = func() { beforeWriting = output.String() }
			streams := plugin.SetupStreams{Output: &output, ErrorOutput: &output, Questions: answering(t, tick(starterPlugin.name), goOn(), declineWriting)}

			plugin.WriteSetup(streams, path, []plugin.Plugin{starterPlugin})

			if strings.Contains(beforeWriting, "so pull_requests has nothing to show") != test.noted {
				t.Fatalf("output:\n%s", output.String())
			}
		})
	}
}

func TestSetupQuestionsSayThatNothingTickedShowsNothing(t *testing.T) {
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
	advising := advisingOfferedPlugin{offeredPlugin: vegetables, advice: plugin.Finding{Severity: plugin.Suggestion, Text: "vegetables are ripe"}}
	path := existingConfiguration(t, existingText)

	output, _ := answer(t, path, answering(t, keepTicked(), goOn()), starterPlugin, advising)

	if strings.Contains(output, advising.advice.Text) || strings.Contains(output, "Plugins that are off") || !strings.Contains(output, "Every setting") {
		t.Fatalf("output:\n%s", output)
	}
}
