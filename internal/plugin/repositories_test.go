package plugin_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
	"github.com/ghmeier/operator/internal/shell"
)

func configurationPathWith(t *testing.T, directory, repositories string) string {
	t.Helper()
	path := filepath.Join(directory, "config.toml")
	if err := os.WriteFile(path, []byte("plugins = []\nrepositories = ["+repositories+"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func hostWith(t *testing.T, repositories string) (*plugin.Host, error) {
	t.Helper()
	return plugin.NewHost("config.toml", configtest.Load(t, "plugins = []\nrepositories = ["+repositories+"]\n"), nil)
}

func setupReport(t *testing.T, path string) string {
	t.Helper()
	var report strings.Builder
	plugin.WriteSetup(plugin.SetupStreams{Output: &report}, path, nil)
	return report.String()
}

func TestTheRepositoryOfADirectoryComesFromTheNamedRemoteElseUpstreamElseOrigin(t *testing.T) {
	const origin, upstream, company = "me/storefront", "acme/storefront", "company/storefront"
	every := map[string]string{"origin": "git@example.test:" + origin, "upstream": "git@example.test:" + upstream, "company": "git@example.test:" + company}
	cases := map[string]struct {
		entry    string
		remotes  map[string]string
		expected string
	}{
		"upstream before origin": {`%q`, every, upstream},
		"origin without one":     {`%q`, map[string]string{"origin": every["origin"], "company": every["company"]}, origin},
		"the named remote":       {`{ path = %q, remote = "company" }`, every, company},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			directory := plugintest.Clone(t, filepath.Join(t.TempDir(), "elsewhere"))
			plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: test.remotes})

			host, err := hostWith(t, fmt.Sprintf(test.entry, directory))

			if err != nil || !slices.Equal(host.Repositories(), []string{test.expected}) || host.Checkouts().Listed(strings.ToUpper(test.expected)) != directory {
				t.Fatalf("repositories = %v, error = %v, expected %q at %q", host.Repositories(), err, test.expected, directory)
			}
		})
	}
}

func TestARelativeDirectoryIsFromTheDirectoryOfTheConfigurationFile(t *testing.T) {
	beside := t.TempDir()
	directory := plugintest.Clone(t, filepath.Join(beside, "storefront"))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: {"origin": "git@example.test:acme/storefront"}})

	report := setupReport(t, configurationPathWith(t, beside, `"./storefront"`))

	if expected := directory + " is acme/storefront (origin)"; !strings.Contains(report, expected) {
		t.Fatalf("report does not contain %q:\n%s", expected, report)
	}
}

func TestSetupWarnsAboutEachDirectoryThatIsLeftOutAndSaysHowToFixIt(t *testing.T) {
	cases := map[string]struct {
		prepare func(t *testing.T, directory string)
		remotes map[string]string
		entry   string
		reason  string
		fix     string
	}{
		"missing": {
			prepare: func(*testing.T, string) {},
			reason:  "there is no such directory", fix: "Clone there",
		},
		"not a checkout": {
			prepare: func(t *testing.T, directory string) { os.MkdirAll(directory, 0o755) },
			reason:  "it is not a git checkout", fix: "root directory of a clone",
		},
		"git fails": {
			prepare: func(t *testing.T, directory string) { plugintest.Clone(t, directory) },
			reason:  "git cannot read its remotes.", fix: "git remote -v",
		},
		"no usual remote": {
			remotes: map[string]string{"company": "git@example.test:acme/storefront"},
			reason:  "it has no upstream or origin remote", fix: `remote = "company"`,
		},
		"no such remote": {
			remotes: map[string]string{"origin": "git@example.test:acme/storefront"},
			entry:   `{ path = %q, remote = "company" }`,
			reason:  `it has no remote named "company"`, fix: "origin",
		},
		"an address without an owner": {
			remotes: map[string]string{"origin": "/srv/storefront.git"},
			reason:  `the address of the origin remote does not end in an owner and a name`, fix: `"owner/name"`,
		},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			beside := t.TempDir()
			directory := filepath.Join(beside, "storefront")
			known := map[string]map[string]string{}
			if test.remotes != nil {
				plugintest.Clone(t, directory)
				known[directory] = test.remotes
			} else {
				test.prepare(t, directory)
			}
			plugintest.ReplaceRemotes(t, known)
			entry := test.entry
			if entry == "" {
				entry = `%q`
			}

			report := setupReport(t, configurationPathWith(t, beside, `"acme/reports", `+fmt.Sprintf(entry, directory)))

			warnings, _, _ := strings.Cut(report[max(strings.Index(report, "Warnings\n"), 0):], "Passed\n")
			for _, expected := range []string{"repositories: " + directory + " is left out: " + test.reason, test.fix} {
				if !strings.Contains(warnings, expected) {
					t.Errorf("the warnings do not contain %q:\n%s", expected, report)
				}
			}
			if strings.Contains(report, "Problems") {
				t.Errorf("a directory that is left out was reported as a problem:\n%s", report)
			}
		})
	}
}

func TestTwoEntriesThatAreTheSameRepositoryAreAnErrorThatNamesBoth(t *testing.T) {
	directory := plugintest.Clone(t, filepath.Join(t.TempDir(), "storefront"))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: {"origin": "git@example.test:Acme/Storefront"}})

	_, err := hostWith(t, fmt.Sprintf(`"acme/storefront", %q`, directory))

	if err == nil || !strings.Contains(err.Error(), `"acme/storefront"`) || !strings.Contains(err.Error(), fmt.Sprintf("%q", directory)) {
		t.Fatalf("error = %v, expected it to name both entries", err)
	}
}

type needsRepositories struct{ plugin.Plugin }

func (needsRepositories) Name() string { return "needs_repositories" }

func (needsRepositories) Setup(*plugin.Host) error {
	return plugin.NoRepositories(errors.New("has no repositories"))
}

func TestAListWithNothingUsableReportsWhyInPlaceOfThePluginsErrors(t *testing.T) {
	first, second := filepath.Join(t.TempDir(), "first"), filepath.Join(t.TempDir(), "second")
	file := configtest.Load(t, fmt.Sprintf("plugins = [\"needs_repositories\"]\nrepositories = [%q, %q]\n", first, second))

	_, err := plugin.NewHost("config.toml", file, []plugin.Plugin{needsRepositories{}})

	if err == nil {
		t.Fatal("expected an error")
	}
	for _, expected := range []string{"no entry that can be used", first, second, "Clone there"} {
		if !strings.Contains(err.Error(), expected) {
			t.Errorf("error %q does not contain %q", err, expected)
		}
	}
	if strings.Contains(err.Error(), "has no repositories") {
		t.Errorf("error %q repeats what a plugin says", err)
	}
}

func TestAHostStartsWhenNothingInTheListCanBeUsedAndNoPluginNeedsIt(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")

	host, err := hostWith(t, fmt.Sprintf("%q", missing))

	if err != nil || len(host.Repositories()) != 0 {
		t.Fatalf("error = %v, expected the host to start", err)
	}
}

func TestSetupDoesNotPrintARemotesAddressNorWhatGitSaysAboutIt(t *testing.T) {
	const token = "secret-token"
	cases := map[string]func(t *testing.T, directory string){
		"an unreadable address": func(t *testing.T, directory string) {
			plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: {"origin": "https://" + token + "@example.test/storefront"}})
		},
		"an address as a remote's name": func(t *testing.T, directory string) {
			plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: {"https://" + token + "@example.test/storefront": "https://example.test/acme/storefront"}})
		},
		"a git error": func(t *testing.T, _ string) {
			original := shell.RunInWithInputContext
			shell.RunInWithInputContext = func(context.Context, string, string, ...string) ([]byte, error) {
				return nil, errors.New("fatal: https://" + token + "@example.test/storefront")
			}
			t.Cleanup(func() { shell.RunInWithInputContext = original })
		},
	}

	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			beside := t.TempDir()
			directory := plugintest.Clone(t, filepath.Join(beside, "storefront"))
			arrange(t, directory)

			report := setupReport(t, configurationPathWith(t, beside, `"acme/reports", "./storefront"`))

			if !strings.Contains(report, directory+" is left out") || strings.Contains(report, token) {
				t.Fatalf("report:\n%s", report)
			}
		})
	}
}

func TestARepositoryWhosePlaceInTheCloneRootIsAnothersListedDirectoryHasNoClone(t *testing.T) {
	cloneRoot := t.TempDir()
	listed := plugintest.Clone(t, filepath.Join(t.TempDir(), "elsewhere"))
	if err := os.Symlink(listed, filepath.Join(cloneRoot, "storefront")); err != nil {
		t.Fatal(err)
	}
	checkouts := plugin.Checkouts{"acme/storefront": listed}

	directory := checkouts.Directory("other/storefront", cloneRoot)

	if directory != "" {
		t.Fatalf("directory = %q, which holds acme/storefront", directory)
	}
}
