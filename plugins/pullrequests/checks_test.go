package pullrequests

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
	"github.com/ghmeier/operator/internal/shell"
)

func setupReportOf(t *testing.T, provider *fakeProvider, cloneRoot string) string {
	t.Helper()
	name := "fake-checks-" + t.Name()
	registerTestProvider(t, name, func(SectionDecoder, []string) (Provider, error) { return provider, nil })
	path := filepath.Join(t.TempDir(), "config.toml")
	text := "plugins = [\"" + pluginName + "\"]\n[pull_requests]\nprovider = \"" + name + "\"\nclone_root = \"" + cloneRoot + "\"\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var report strings.Builder
	plugin.WriteSetup(plugin.SetupStreams{Output: &report}, path, []plugin.Plugin{&pullRequestsPlugin{}})
	return report.String()
}

func withWorktrunk(t *testing.T, installed bool) {
	t.Helper()
	original := shell.LookPath
	t.Cleanup(func() { shell.LookPath = original })
	shell.LookPath = func(program string) (string, error) {
		if program == "wt" && !installed {
			return "", errors.New("not found")
		}
		return "/bin/" + program, nil
	}
}

func TestSetupWarnsOnceNamingEveryRepositoryWithoutAClone(t *testing.T) {
	withWorktrunk(t, true)
	provider := newFakeProvider()
	cloneRoot := t.TempDir()
	cloned, missing := provider.repositories[:2], provider.repositories[2:]
	for _, repository := range cloned {
		if err := os.Mkdir(filepath.Join(cloneRoot, repository.Name), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	report := setupReportOf(t, provider, cloneRoot)

	if count := strings.Count(report, "clones of some repositories are missing"); count != 1 {
		t.Fatalf("the report has %d warnings about missing clones, expected one:\n%s", count, report)
	}
	for _, repository := range missing {
		if !strings.Contains(report, filepath.Join(cloneRoot, repository.Name)) {
			t.Fatalf("the report does not name the missing clone of %s:\n%s", repository.Name, report)
		}
	}
	for _, repository := range cloned {
		if strings.Contains(report, filepath.Join(cloneRoot, repository.Name)) {
			t.Fatalf("the report names the clone of %s, which exists:\n%s", repository.Name, report)
		}
	}
}

func listedDirectoryText(t *testing.T, provider *fakeProvider, cloneRoot string) (text, directory string) {
	t.Helper()
	listed := provider.repositories[0]
	directory = plugintest.Clone(t, filepath.Join(t.TempDir(), "elsewhere"))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: {"origin": "git@example.test:" + strings.ToUpper(listed.Owner) + "/" + listed.Name + ".git"}})
	registerTestProvider(t, "listed-directory", func(SectionDecoder, []string) (Provider, error) { return provider, nil })
	text = fmt.Sprintf("plugins = [%q]\nrepositories = [%q]\n[pull_requests]\nprovider = \"listed-directory\"\nclone_root = %q\n", pluginName, directory, cloneRoot)
	return text, directory
}

func TestRowsTakeTheListedDirectoryAsTheirCheckoutAndOtherwiseTheCloneRoot(t *testing.T) {
	provider, cloneRoot := newFakeProvider(), t.TempDir()
	text, directory := listedDirectoryText(t, provider, cloneRoot)
	host, err := newHostFromText(t, text, &pullRequestsPlugin{})
	if err != nil {
		t.Fatal(err)
	}

	plugintest.Start(t, host.Model())

	rows := host.Rows(BoardName)
	if len(rows) == 0 {
		t.Fatal("no rows loaded")
	}
	for _, row := range rows {
		loaded := row.(Row)
		expected := filepath.Join(cloneRoot, loaded.PullRequest.Repository.Name)
		if loaded.PullRequest.Repository == provider.repositories[0] {
			expected = directory
		}
		if loaded.Checkout != expected {
			t.Fatalf("checkout of %s = %q, expected %q", loaded.PullRequest.Repository.FullName(), loaded.Checkout, expected)
		}
	}
}

func TestSetupSaysNothingAboutTheCloneRootWhenEveryRepositoryHasAListedDirectory(t *testing.T) {
	withWorktrunk(t, true)
	provider, cloneRoot := newFakeProvider(), filepath.Join(t.TempDir(), "absent")
	provider.repositories = provider.repositories[:1]
	text, _ := listedDirectoryText(t, provider, cloneRoot)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var report strings.Builder

	plugin.WriteSetup(plugin.SetupStreams{Output: &report}, path, []plugin.Plugin{&pullRequestsPlugin{}})

	if strings.Contains(report.String(), cloneRoot) {
		t.Fatalf("report:\n%s", report.String())
	}
}

func TestSetupExpectsNoCloneOfARepositoryListedByNameUnlessThePluginSaysWhereClonesAre(t *testing.T) {
	cases := map[string]struct {
		setCloneRoot bool
		ownList      bool
		warns        bool
	}{
		"listed by name at the top": {},
		"a clone_root of its own":   {setCloneRoot: true, warns: true},
		"a list of the provider":    {ownList: true, warns: true},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			withWorktrunk(t, true)
			t.Setenv("HOME", t.TempDir())
			provider := newFakeProvider()
			provider.repositories = provider.repositories[:1]
			registerTestProvider(t, "named", func(SectionDecoder, []string) (Provider, error) {
				return ownListProvider{provider, test.ownList}, nil
			})
			text := fmt.Sprintf("plugins = [%q]\nrepositories = [%q]\n[pull_requests]\nprovider = \"named\"\n", pluginName, provider.repositories[0].FullName())
			if test.setCloneRoot {
				text += "clone_root = \"~/git\"\n"
			}
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			var report strings.Builder

			plugin.WriteSetup(plugin.SetupStreams{Output: &report}, path, []plugin.Plugin{&pullRequestsPlugin{}})

			if strings.Contains(report.String(), "clone_root") != test.warns {
				t.Fatalf("report:\n%s", report.String())
			}
		})
	}
}

type ownListProvider struct {
	*fakeProvider
	ownList bool
}

func (provider ownListProvider) ListsItsOwnRepositories() bool { return provider.ownList }

func TestSetupWarnsWhenWorktrunkIsNotOnThePath(t *testing.T) {
	withWorktrunk(t, false)

	report := setupReportOf(t, newFakeProvider(), t.TempDir())

	if !strings.Contains(report, "wt is not on the PATH, so the v key") {
		t.Fatalf("report:\n%s", report)
	}
}
