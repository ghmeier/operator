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
	return loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()))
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

	loaded, err := loadSettings(configtest.Load(t, "[agent_plans]\nrepositories = [\"storefront\"]\n").Section, configtest.ResolveIn(directory))

	if err != nil || len(loaded.checkouts) != 1 || loaded.checkouts[0].path != path {
		t.Fatalf("checkouts = %v, error = %v, expected %q", loaded.checkouts, err, path)
	}
}

func TestSettingsRejectAnEmptyListAndAMissingTable(t *testing.T) {
	installFakeApl(t, false)
	_, emptyError := loadSettingsFor(t)
	_, missingError := loadSettings(configtest.Load(t, "").Section, configtest.ResolveIn(t.TempDir()))

	assertRejected(t, emptyError, "at least one")
	assertRejected(t, missingError, "at least one")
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
	configured, configuredError := loadSettings(configtest.Load(t, fmt.Sprintf("[agent_plans]\nrepositories = [%q]\nprovider = \"gitea\"\n", checkout)).Section, configtest.ResolveIn(t.TempDir()))

	if defaultError != nil || configuredError != nil {
		t.Fatalf("errors = %v and %v", defaultError, configuredError)
	}
	if defaulted.providerName != "github" || configured.providerName != "gitea" {
		t.Fatalf("provider names = %q and %q", defaulted.providerName, configured.providerName)
	}
}

func TestAnUnknownProviderIsAnErrorNamingTheTableAndTheSupportedProviders(t *testing.T) {
	installFakeApl(t, false)

	_, err := newProvider("gitea")

	if err == nil || !strings.Contains(err.Error(), "[agent_plans]") || !strings.Contains(err.Error(), "gitea") || !strings.Contains(err.Error(), "github") {
		t.Fatalf("error = %v", err)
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

	loaded, err := loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()))

	if err != nil || len(loaded.checkouts) != 1 {
		t.Fatalf("checkouts = %v, error = %v", loaded.checkouts, err)
	}
	if expected := []string{filepath.Join(home, "bin", "agents"), "docs"}; !slices.Equal(received.Command, expected) {
		t.Fatalf("command = %q, expected %q", received.Command, expected)
	}
}

func TestAnUnknownDocumentsProviderIsAnErrorNamingTheKeyAndTheSupportedProviders(t *testing.T) {
	installFakeApl(t, false)
	text := fmt.Sprintf("[agent_plans]\nrepositories = [%q]\ndocuments = \"wiki\"\n", checkoutIn(t, t.TempDir(), "storefront"))

	_, err := loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), `[agent_plans] documents "wiki"`) || !strings.Contains(err.Error(), "apl") {
		t.Fatalf("error = %v", err)
	}
}
