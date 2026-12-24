package agentsessions

import (
	"context"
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

func replaceCommonDirectories(t *testing.T, commonByDirectory map[string]string) {
	t.Helper()
	original := shell.RunInWithInputContext
	t.Cleanup(func() { shell.RunInWithInputContext = original })
	shell.RunInWithInputContext = func(ctx context.Context, directory, input string, arguments ...string) ([]byte, error) {
		if common, known := commonByDirectory[directory]; known && arguments[len(arguments)-1] == "--git-common-dir" {
			return []byte(common + "\n"), nil
		}
		return original(ctx, directory, input, arguments...)
	}
}

func TestASessionInAListedDirectoryIsInThatRepositoryAndOtherSessionsKeepTheirName(t *testing.T) {
	cases := map[string]struct {
		directory func(listedWorktree, other string) string
		marked    bool
	}{
		"a worktree of the listed checkout": {func(listedWorktree, _ string) string { return listedWorktree }, true},
		"another checkout":                  {func(_, other string) string { return other }, false},
		"on another device":                 {func(string, string) string { return "" }, false},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			listed := plugintest.Clone(t, filepath.Join(parent, "shop"))
			link := filepath.Join(parent, "link")
			if err := os.Symlink(listed, link); err != nil {
				t.Fatal(err)
			}
			worktree, other := t.TempDir(), plugintest.Clone(t, filepath.Join(t.TempDir(), "shop"))
			plugintest.ReplaceRemotes(t, map[string]map[string]string{link: {"origin": "git@example.test:Acme/Storefront"}})
			replaceCommonDirectories(t, map[string]string{
				link:     filepath.Join(link, ".git"),
				worktree: filepath.Join(listed, ".git"),
				other:    filepath.Join(other, ".git"),
			})
			fixture := newBoardFixture()
			fixture.topLevel = fmt.Sprintf("repositories = [%q]\n", link)
			session := onBranch("sessionmark", "shop", fixture.signIn.HeadBranch)
			session.Directory = test.directory(worktree, other)

			model := fixture.start(t, &fakeProvider{sessions: []Session{session}})

			if line := lineWith(model, fixture.signIn.Title); strings.Contains(line, "🤖") != test.marked {
				t.Fatalf("row: %q", line)
			}
		})
	}
}

func TestASessionInAListedDirectoryIsNamedWithItsOwnerWhenTwoListedRepositoriesShareAName(t *testing.T) {
	directory := t.TempDir()
	replaceCommonDirectories(t, map[string]string{directory: directory})
	listed := newListedRepositories([]string{"acme/storefront", "other/storefront"}, plugin.Checkouts{"other/storefront": directory})

	name, found := listed.repositoryAt(directory)

	if !found || name != "other/storefront" {
		t.Fatalf("name = %q, found = %v", name, found)
	}
}

func TestAPullRequestASessionListsIsItsOwnWhateverTheCaseOfTheRepository(t *testing.T) {
	fixture := newBoardFixture()
	session := fixture.mentioning("dev", fixture.signIn)
	session.PullRequests[0].Repository = strings.ToUpper(session.PullRequests[0].Repository)

	worked := worksOnPullRequest(session, fixture.signIn)

	if !worked {
		t.Fatalf("%v is not matched to %s", session.PullRequests, fixture.signIn.Repository.FullName())
	}
}

func TestAGitFailureIsNotAskedAboutAgainOnTheNextRefresh(t *testing.T) {
	asked := 0
	original := shell.RunInWithInputContext
	t.Cleanup(func() { shell.RunInWithInputContext = original })
	shell.RunInWithInputContext = func(context.Context, string, string, ...string) ([]byte, error) {
		asked++
		return nil, errors.New("fatal: not a git repository")
	}
	listed := newListedRepositories([]string{"acme/storefront"}, plugin.Checkouts{"acme/storefront": t.TempDir()})
	directory := t.TempDir()

	listed.repositoryAt(directory)
	listed.repositoryAt(directory)

	if asked != 1 {
		t.Fatalf("git was asked %d times", asked)
	}
}
