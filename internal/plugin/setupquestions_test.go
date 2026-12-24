package plugin_test

import (
	"flag"
	"io"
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

func answer(t *testing.T, path string, input io.Reader, offered ...plugin.Plugin) (string, bool) {
	t.Helper()
	var output strings.Builder
	problems, _ := plugin.WriteSetup(plugin.SetupStreams{Input: input, Output: &output, ErrorOutput: &output, Interactive: true}, path, offered)
	return output.String(), problems
}

func typedAnswers(lines ...string) io.Reader {
	return strings.NewReader(strings.Join(lines, "\n") + "\n")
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

	output, problems := answer(t, path, typedAnswers("2", "", directory, "acme/reports", "", ""), starterPlugin, vegetables)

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

	output, _ := answer(t, path, typedAnswers("1", "", "n"), starterPlugin, vegetables)

	if !strings.Contains(output, "Remove the example repository: "+config.PlaceholderRepository) {
		t.Fatalf("output:\n%s", output)
	}
}

func TestSetupQuestionsLeaveAFileAloneAndAskNothingToWriteWhenEnterIsPressedThroughout(t *testing.T) {
	path := existingConfiguration(t, existingText)

	output, _ := answer(t, path, typedAnswers("", ""), starterPlugin, vegetables)

	if textOf(t, path) != existingText || strings.Contains(output, "Write this to") {
		t.Fatalf("file:\n%s\noutput:\n%s", textOf(t, path), output)
	}
}

func TestSetupQuestionsWriteNothingWhenTheChangesAreNotAccepted(t *testing.T) {
	cases := map[string]string{"declined": "2\n\n\nn\n", "end of input": "2\n\n\n"}

	for name, typed := range cases {
		t.Run(name, func(t *testing.T) {
			existing := existingConfiguration(t, existingText)
			missing := newConfigurationPath(t)

			answer(t, existing, strings.NewReader(typed), starterPlugin, vegetables)
			output, problems := answer(t, missing, strings.NewReader(typed), starterPlugin, vegetables)

			if textOf(t, existing) != existingText {
				t.Fatalf("the file changed:\n%s", textOf(t, existing))
			}
			if _, err := os.Stat(missing); !os.IsNotExist(err) || problems || !strings.HasSuffix(output, "Nothing was written.\n") {
				t.Fatalf("problems = %v, stat error = %v, output:\n%s", problems, err, output)
			}
		})
	}
}

func TestSetupQuestionsKeepTheOrderOfThePluginsAndLeaveOnOnesTheyDoNotOffer(t *testing.T) {
	path := existingConfiguration(t, "plugins = [\"sample\", \"pull_requests\"]\n")

	output, _ := answer(t, path, typedAnswers("9", "2", "", "", "y"), starterPlugin, vegetables, sample)

	expected := []string{sample.name, starterPlugin.name, vegetables.name}
	if !slices.Equal(loaded(t, path).Plugins, expected) || !strings.Contains(output, "Type numbers from 1 to 2") || strings.Contains(output, sample.description.Adds) {
		t.Fatalf("plugins = %v, expected %v, output:\n%s", loaded(t, path).Plugins, expected, output)
	}
}

func TestSetupQuestionsDoNotAddARepositoryThatCannotBeUsedOrIsListed(t *testing.T) {
	_, directory := cloneInHome(t, "copy", "Acme/Storefront")
	missing := filepath.Join(t.TempDir(), "missing")
	cases := map[string]struct {
		typed    string
		expected string
	}{
		"no such directory":              {missing, "there is no such directory. Clone there"},
		"neither a name nor a directory": {"storefront", `must be written as "owner/name"`},
		"listed under another spelling":  {"ACME/STOREFRONT", "is listed already"},
		"listed, typed as its directory": {directory, "Acme/Storefront is listed already"},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			path := existingConfiguration(t, existingText)

			output, _ := answer(t, path, typedAnswers("", test.typed, ""), starterPlugin)

			if textOf(t, path) != existingText || !strings.Contains(output, test.expected) {
				t.Fatalf("expected %q, file:\n%s\noutput:\n%s", test.expected, textOf(t, path), output)
			}
		})
	}
}

func TestSetupQuestionsReadARelativeDirectoryFromTheWorkingDirectory(t *testing.T) {
	home, _ := cloneInHome(t, "storefront", "acme/billing")
	t.Chdir(home)
	path := existingConfiguration(t, existingText)

	output, _ := answer(t, path, typedAnswers("", "./storefront", "", "y"), starterPlugin)

	expected := []string{"~/storefront", "acme/storefront"}
	if !slices.Equal(writtenRepositories(loaded(t, path)), expected) {
		t.Fatalf("repositories = %v, expected %v, output:\n%s", writtenRepositories(loaded(t, path)), expected, output)
	}
}

func TestSetupQuestionsKeepALinkedFileALinkWithItsMode(t *testing.T) {
	target := existingConfiguration(t, existingText)
	link := filepath.Join(t.TempDir(), "config.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	answer(t, link, typedAnswers("", "acme/reports", "", "y"), starterPlugin)

	pointed, linkErr := os.Readlink(link)
	info, err := os.Stat(target)
	if linkErr != nil || err != nil || pointed != target || info.Mode().Perm() != 0o600 || !strings.Contains(textOf(t, target), "acme/reports") {
		t.Fatalf("link = %q (%v), mode = %v (%v), file:\n%s", pointed, linkErr, info.Mode(), err, textOf(t, target))
	}
}

type readerFunc func([]byte) (int, error)

func (read readerFunc) Read(buffer []byte) (int, error) { return read(buffer) }

func TestSetupQuestionsLeaveAFileThatChangedWhileTheyWereAsked(t *testing.T) {
	const changed = "# edited elsewhere\n"
	for name, path := range map[string]string{"existing": existingConfiguration(t, existingText), "new": newConfigurationPath(t)} {
		t.Run(name, func(t *testing.T) {
			editElsewhere := readerFunc(func([]byte) (int, error) {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					return 0, err
				}
				if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
					return 0, err
				}
				return 0, io.EOF
			})

			output, problems := answer(t, path, io.MultiReader(typedAnswers("", "acme/reports", ""), editElsewhere, typedAnswers("y")), starterPlugin)

			if textOf(t, path) != changed || !problems || !strings.Contains(output, "Run opr --setup again") {
				t.Fatalf("problems = %v, file:\n%s\noutput:\n%s", problems, textOf(t, path), output)
			}
		})
	}
}

func TestSetupQuestionsShowWhatToPasteWhenTheFileCannotBeEdited(t *testing.T) {
	const text = "plugins = [\n  \"pull_requests\", # keep\n]\n"
	path := existingConfiguration(t, text)

	output, _ := answer(t, path, typedAnswers("2", "", ""), starterPlugin, vegetables)

	if textOf(t, path) != text || !strings.Contains(output, "Could not edit "+path+" safely") || !strings.Contains(output, `  plugins = ["pull_requests", "vegetables"]`) {
		t.Fatalf("file:\n%s\noutput:\n%s", textOf(t, path), output)
	}
}

func TestSetupQuestionsSayHowToConnectClaudeCodeToTheAddressTheyWrote(t *testing.T) {
	path := existingConfiguration(t, existingText)

	output, _ := answer(t, path, typedAnswers("2", "", "", "y"), starterPlugin, vegetables)

	expected := "To let Claude Code use opr's tools, run: claude mcp add --transport http --scope user opr http://" + loaded(t, path).MCP.Address + "/mcp\n"
	if !strings.Contains(output, expected) {
		t.Fatalf("expected %q in:\n%s", expected, output)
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

	output, _ := answer(t, path, typedAnswers("", ""), starterPlugin, advising)

	if strings.Contains(output, advising.advice.Text) || strings.Contains(output, "Plugins that are off") || !strings.Contains(output, "Every setting") {
		t.Fatalf("output:\n%s", output)
	}
}
