package agentplans

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
)

func checkoutIn(t *testing.T, parent, name string) string {
	t.Helper()
	path := filepath.Join(parent, name)
	if err := os.MkdirAll(filepath.Join(path, ".apl"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func loadSettingsFor(t *testing.T, repositories ...string) (settings, error) {
	t.Helper()
	quoted := make([]string, len(repositories))
	for index, repository := range repositories {
		quoted[index] = fmt.Sprintf("%q", repository)
	}
	text := "[agent_plans]\nrepositories = [" + strings.Join(quoted, ", ") + "]\n"
	return loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()), nil, nil)
}

func assertRejected(t *testing.T, err error, fragments ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error naming %v", fragments)
	}
	for _, fragment := range append([]string{"[agent_plans] repositories"}, fragments...) {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("error %q does not mention %q", err, fragment)
		}
	}
}

func TestSettingsReadEachCheckoutWithItsBaseNameAsItsName(t *testing.T) {
	installFakeApl(t, false)
	parent := t.TempDir()
	first, second := checkoutIn(t, parent, "storefront"), checkoutIn(t, parent, "warehouse")

	loaded, err := loadSettingsFor(t, first, second)

	if err != nil {
		t.Fatal(err)
	}
	expected := [][2]string{{"storefront", first}, {"warehouse", second}}
	var found [][2]string
	for _, loadedCheckout := range loaded.checkouts {
		found = append(found, [2]string{loadedCheckout.name, loadedCheckout.path})
	}
	if !reflect.DeepEqual(found, expected) {
		t.Fatalf("checkouts = %v, expected %v", found, expected)
	}
}

func TestSettingsExpandALeadingTildeInACheckoutPath(t *testing.T) {
	installFakeApl(t, false)
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := checkoutIn(t, home, "storefront")

	loaded, err := loadSettingsFor(t, "~/storefront")

	if err != nil || len(loaded.checkouts) != 1 || loaded.checkouts[0].path != path {
		t.Fatalf("checkouts = %v, error = %v", loaded.checkouts, err)
	}
}

func TestSettingsFindARelativeCheckoutFromTheConfigurationDirectory(t *testing.T) {
	installFakeApl(t, false)
	directory := t.TempDir()
	path := checkoutIn(t, directory, "storefront")

	loaded, err := loadSettings(configtest.Load(t, "[agent_plans]\nrepositories = [\"storefront\"]\n").Section, configtest.ResolveIn(directory), nil, nil)

	if err != nil || len(loaded.checkouts) != 1 || loaded.checkouts[0].path != path {
		t.Fatalf("checkouts = %v, error = %v, expected %q", loaded.checkouts, err, path)
	}
}

func TestSettingsRejectAnEmptyListEvenWithSharedRepositories(t *testing.T) {
	installFakeApl(t, false)
	section := configtest.Load(t, "[agent_plans]\nrepositories = []\n").Section

	_, err := loadSettings(section, configtest.ResolveIn(t.TempDir()), []string{"acme/storefront"}, nil)

	assertRejected(t, err, "at least one", "top-level repositories")
}

func TestSettingsTakeCheckoutsFromTheOwnListOrElseFromTheSharedDirectories(t *testing.T) {
	installFakeApl(t, false)
	documented := checkoutIn(t, t.TempDir(), "elsewhere")
	listed := checkoutIn(t, t.TempDir(), "warehouse")
	bare := t.TempDir()
	notADirectory := t.TempDir()
	if err := os.WriteFile(filepath.Join(notADirectory, ".apl"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	checkouts := plugin.Checkouts{"acme/storefront": documented, "acme/billing": bare, "acme/reports": notADirectory}
	own := fmt.Sprintf("[agent_plans]\nrepositories = [%q]\n", listed)
	for name, example := range map[string]struct {
		table    string
		shared   []string
		expected []string
	}{
		"own":                         {own, nil, []string{listed}},
		"shared":                      {"", []string{"acme/billing", "acme/reports", "acme/uncloned", "acme/storefront"}, []string{documented}},
		"own in place of shared":      {own, []string{"acme/storefront"}, []string{listed}},
		"neither is reported as such": {"", nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			section := configtest.Load(t, example.table).Section

			loaded, err := loadSettings(section, configtest.ResolveIn(t.TempDir()), example.shared, checkouts)

			if example.expected == nil {
				assertRejected(t, err, "top of the file")
				return
			}
			var paths []string
			for _, loadedCheckout := range loaded.checkouts {
				paths = append(paths, loadedCheckout.path)
			}
			if err != nil || !slices.Equal(paths, example.expected) {
				t.Fatalf("checkouts = %q, error = %v, expected %q", paths, err, example.expected)
			}
		})
	}
}

func TestSettingsNameASharedCheckoutForItsRepositoryAndAddTheOwnerWhenTwoShareTheName(t *testing.T) {
	installFakeApl(t, false)
	checkouts := plugin.Checkouts{}
	repositories := []string{"acme/storefront", "other/storefront", "acme/billing"}
	for _, repository := range repositories {
		checkouts[repository] = checkoutIn(t, t.TempDir(), "elsewhere")
	}
	section := configtest.Load(t, "").Section

	loaded, err := loadSettings(section, configtest.ResolveIn(t.TempDir()), repositories, checkouts)

	var names []string
	for _, loadedCheckout := range loaded.checkouts {
		names = append(names, loadedCheckout.name)
	}
	if expected := []string{repositories[0], repositories[1], "billing"}; err != nil || !slices.Equal(names, expected) {
		t.Fatalf("names = %q, error = %v, expected %q", names, err, expected)
	}
}

func TestSettingsRejectAPathThatDoesNotExistAndADirectoryWithoutAnAplDirectory(t *testing.T) {
	installFakeApl(t, false)
	missing := filepath.Join(t.TempDir(), "missing")
	bare := t.TempDir()

	_, missingError := loadSettingsFor(t, missing)
	_, bareError := loadSettingsFor(t, bare)

	assertRejected(t, missingError, missing)
	assertRejected(t, bareError, bare, ".apl")
}

func TestSettingsAcceptAnAplDirectoryThatIsASymbolicLink(t *testing.T) {
	installFakeApl(t, false)
	parent := t.TempDir()
	main := checkoutIn(t, parent, "storefront")
	worktree := filepath.Join(parent, "storefront.feature")
	if err := os.Mkdir(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(main, ".apl"), filepath.Join(worktree, ".apl")); err != nil {
		t.Fatal(err)
	}

	_, err := loadSettingsFor(t, worktree)

	if err != nil {
		t.Fatal(err)
	}
}

func TestSettingsRejectTwoCheckoutsWithTheSameBaseName(t *testing.T) {
	installFakeApl(t, false)
	first, second := checkoutIn(t, t.TempDir(), "storefront"), checkoutIn(t, t.TempDir(), "storefront")

	_, err := loadSettingsFor(t, first, second)

	assertRejected(t, err, first, second, `"storefront"`)
}

func TestSettingsDefaultTheProviderToGitHubAndReadAConfiguredOne(t *testing.T) {
	checkout := checkoutIn(t, t.TempDir(), "storefront")
	installFakeApl(t, false)

	defaulted, defaultError := loadSettingsFor(t, checkout)
	configured, configuredError := loadSettings(configtest.Load(t, fmt.Sprintf("[agent_plans]\nrepositories = [%q]\nprovider = \"gitea\"\n", checkout)).Section, configtest.ResolveIn(t.TempDir()), nil, nil)

	if defaultError != nil || configuredError != nil {
		t.Fatalf("errors = %v and %v", defaultError, configuredError)
	}
	if defaulted.providerName != "github" || configured.providerName != "gitea" {
		t.Fatalf("provider names = %q and %q", defaulted.providerName, configured.providerName)
	}
}

func TestAnUnknownProviderIsAnErrorNamingTheTableTheKeyAndTheSupportedProviders(t *testing.T) {
	installFakeApl(t, false)
	_, loginsError := newProvider("gitea")
	_, documentsError := newDocuments("wiki", DocumentsSettings{})

	for _, example := range []struct {
		err       error
		fragments []string
	}{
		{loginsError, []string{"[agent_plans] provider", "gitea", "github"}},
		{documentsError, []string{"[agent_plans] documents", "wiki", "apl"}},
	} {
		for _, fragment := range example.fragments {
			if example.err == nil || !strings.Contains(example.err.Error(), fragment) {
				t.Fatalf("error = %v, expected it to mention %q", example.err, fragment)
			}
		}
	}
}

type documentsWithoutDirectory struct{ *fakeApl }

func (documentsWithoutDirectory) Directory() string { return "" }

func TestSettingsBuildTheNamedDocumentsProviderFromTheResolvedCommandAndNeedNoDirectoryWhenItHasNone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	checkout := filepath.Join(t.TempDir(), "storefront")
	if err := os.MkdirAll(checkout, 0o755); err != nil {
		t.Fatal(err)
	}
	var received DocumentsSettings
	apl := installFakeApl(t, false)
	documentsProviders.Register("external", func(settings DocumentsSettings) (Documents, error) {
		received = settings
		return documentsWithoutDirectory{apl}, nil
	})
	t.Cleanup(func() { documentsProviders.Unregister("external") })
	text := fmt.Sprintf("[agent_plans]\nrepositories = [%q]\ndocuments = \"external\"\ncommand = [\"~/bin/agents\", \"docs\"]\n", checkout)

	loaded, err := loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()), nil, nil)

	if err != nil || len(loaded.checkouts) != 1 {
		t.Fatalf("checkouts = %v, error = %v", loaded.checkouts, err)
	}
	if expected := []string{filepath.Join(home, "bin", "agents"), "docs"}; !slices.Equal(received.Command, expected) {
		t.Fatalf("command = %q, expected %q", received.Command, expected)
	}
}

func TestASharedRepositoryNeedsOnlyItsDirectoryWhenTheDocumentsProviderHasNone(t *testing.T) {
	apl := installFakeApl(t, false)
	documentsProviders.Register("external", func(DocumentsSettings) (Documents, error) { return documentsWithoutDirectory{apl}, nil })
	t.Cleanup(func() { documentsProviders.Unregister("external") })
	bare := t.TempDir()
	section := configtest.Load(t, "[agent_plans]\ndocuments = \"external\"\n").Section

	loaded, err := loadSettings(section, configtest.ResolveIn(t.TempDir()), []string{"acme/storefront", "acme/missing"}, plugin.Checkouts{"acme/storefront": bare})

	if err != nil || len(loaded.checkouts) != 1 || loaded.checkouts[0].path != bare {
		t.Fatalf("checkouts = %v, error = %v, expected %q", loaded.checkouts, err, bare)
	}
}
