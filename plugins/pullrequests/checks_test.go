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
	plugin.WriteSetup(&report, path, []plugin.Plugin{&pullRequestsPlugin{}})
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

func sharedCloneRootText(t *testing.T, provider *fakeProvider, cloneRoot string) string {
	t.Helper()
	registerTestProvider(t, "shared-clone-root", func(SectionDecoder, []string) (Provider, error) { return provider, nil })
	return fmt.Sprintf("plugins = [%q]\nclone_root = %q\n[pull_requests]\nprovider = \"shared-clone-root\"\n", pluginName, cloneRoot)
}

func TestRowsTakeTheCheckoutFromTheSharedCloneRoot(t *testing.T) {
	cloneRoot := t.TempDir()
	host, err := newHostFromText(t, sharedCloneRootText(t, newFakeProvider(), cloneRoot), &pullRequestsPlugin{})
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
		if expected := filepath.Join(cloneRoot, loaded.PullRequest.Repository.Name); loaded.Checkout != expected {
			t.Fatalf("checkout = %q, expected %q", loaded.Checkout, expected)
		}
	}
}

func TestSetupNamesTheSharedCloneRootAsTheSettingWhenItWasUsed(t *testing.T) {
	withWorktrunk(t, true)
	cloneRoot := filepath.Join(t.TempDir(), "absent")
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(sharedCloneRootText(t, newFakeProvider(), cloneRoot)), 0o600); err != nil {
		t.Fatal(err)
	}
	var report strings.Builder

	plugin.WriteSetup(&report, path, []plugin.Plugin{&pullRequestsPlugin{}})

	expected := fmt.Sprintf("  clone_root %q is not a directory", cloneRoot)
	if !strings.Contains(report.String(), expected) {
		t.Fatalf("report does not contain %q:\n%s", expected, report.String())
	}
}

func TestSetupWarnsWhenWorktrunkIsNotOnThePath(t *testing.T) {
	withWorktrunk(t, false)

	report := setupReportOf(t, newFakeProvider(), t.TempDir())

	if !strings.Contains(report, "wt is not on the PATH, so the v key") {
		t.Fatalf("report:\n%s", report)
	}
}
