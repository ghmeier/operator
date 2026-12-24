package agentplans

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
	"github.com/ghmeier/operator/plugins/pullrequests"
	"github.com/ghmeier/operator/plugins/pullrequests/pullrequeststest"
	"github.com/ghmeier/operator/plugins/requests"
	"github.com/ghmeier/operator/plugins/requests/requeststest"
)

func modelOfTwoOwnersInOtherDirectoryNames(t *testing.T, apl *fakeApl, tables string, first, second doc) *plugin.Model {
	t.Helper()
	firstDirectory := plugintest.Clone(t, apl.newCheckout(t, "shop", first))
	secondDirectory := plugintest.Clone(t, apl.newCheckout(t, "fork", second))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{
		firstDirectory:  {"origin": "git@example.test:acme/storefront"},
		secondDirectory: {"origin": "git@example.test:other/storefront"},
	})
	text := fmt.Sprintf("repositories = [%q, %q]\n%s[editor]\ncommand = [\"test-editor\"]\n", firstDirectory, secondDirectory, tables)
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), plugin.Registered())
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	plugintest.Start(t, model)
	plugintest.Resize(t, model, 200, 30)
	return model
}

func TestPlanColumnOfAPullRequestMatchesTheDirectoryOfItsOwnRepository(t *testing.T) {
	links := []Link{{Branch: "feature/sign-in", Commit: "aaa"}}
	first := doc{file: "plan/sign-in.md", kind: "plan", title: "Plan for the first", links: links}
	second := doc{file: "plan/sign-in.md", kind: "plan", title: "Plan for the second", links: links}
	open := []pullrequests.PullRequest{
		{Repository: pullrequests.Repository{Owner: "acme", Name: "storefront"}, Number: 1, Title: "First sign-in", URL: "https://example.test/pull/1", HeadBranch: "feature/sign-in"},
		{Repository: pullrequests.Repository{Owner: "other", Name: "storefront"}, Number: 2, Title: "Second sign-in", URL: "https://example.test/pull/2", HeadBranch: "feature/sign-in"},
	}
	provider := &servingTwoRepositories{Provider: pullrequeststest.Provider{Source: open[0].Repository, Open: open}, second: open[1].Repository}
	tables := fmt.Sprintf("plugins = [%q, %q]\n[pull_requests]\nprovider = %q\n", pullrequests.BoardName, pluginName, pullrequeststest.Register(t, provider))

	model := modelOfTwoOwnersInOtherDirectoryNames(t, installFakeApl(t, false), tables, first, second)

	for title, plan := range map[string]string{open[0].Title: first.title, open[1].Title: second.title} {
		if line := lineWith(model, title); !strings.Contains(line, plan) || strings.Contains(line, "+1") {
			t.Errorf("row of %q: %q, expected only %q", title, line, plan)
		}
	}
}

func TestPlanColumnOfARequestMatchesOnlyTheDirectoryOfItsOwnRepository(t *testing.T) {
	request := requests.Request{ID: "other/storefront#3", URL: "https://example.test/issues/3", Key: "issue-3", KeyRepository: "other/storefront", Repository: "other/storefront", Title: "Retry failed payments"}
	first := doc{file: "plan/issue-3.md", kind: "plan", title: "Plan for the first"}
	second := doc{file: "plan/issue-3.md", kind: "plan", title: "Plan for the second"}
	tables := fmt.Sprintf("plugins = [%q, %q]\n%s", requests.BoardName, pluginName, requeststest.Register(t, t.TempDir(), request))

	model := modelOfTwoOwnersInOtherDirectoryNames(t, installFakeApl(t, false), tables, first, second)

	if line := lineWith(model, request.Title); !strings.Contains(line, second.title) || strings.Contains(line, "+1") {
		t.Fatalf("row: %q", line)
	}
}

func TestTheProviderIsToldTheRepositoryOfAListedDirectory(t *testing.T) {
	links := []Link{{Branch: "feature/sign-in", Commit: "aaa"}}
	first := doc{file: "plan/sign-in.md", kind: "plan", title: "Plan for the first", links: links}
	second := doc{file: "plan/sign-in.md", kind: "plan", title: "Plan for the second", links: links}
	apl := installFakeApl(t, false)
	apl.gitLog = gitEntry("Ada Lovelace", "ada@example.test", "aaa", first.file)

	modelOfTwoOwnersInOtherDirectoryNames(t, apl, fmt.Sprintf("plugins = [%q]\n", pluginName), first, second)

	asked := apl.provider.repositoriesAsked
	if len(apl.provider.asked) == 0 || len(apl.provider.linksAsked) == 0 || slices.ContainsFunc(asked, func(repository string) bool { return repository == "" }) ||
		!slices.Contains(asked, "acme/storefront") || !slices.Contains(asked, "other/storefront") {
		t.Fatalf("repositories asked about = %q, logins asked = %q, links asked = %v", asked, apl.provider.asked, apl.provider.linksAsked)
	}
}

func TestARequestOfARepositoryThatIsNotListedGetsNoPlanFromAnothersDirectory(t *testing.T) {
	request := requests.Request{ID: "other/storefront#3", URL: "https://example.test/issues/3", Key: "issue-3", KeyRepository: "other/storefront", Repository: "other/storefront", Title: "Retry failed payments"}
	apl := installFakeApl(t, false)
	directory := plugintest.Clone(t, apl.newCheckout(t, "storefront", doc{file: "plan/issue-3.md", kind: "plan", title: "Plan for the first", body: "Retry issue-3.\n"}))
	plugintest.ReplaceRemotes(t, map[string]map[string]string{directory: {"origin": "git@example.test:acme/storefront"}})
	text := fmt.Sprintf("repositories = [%q]\nplugins = [%q, %q]\n%s", directory, requests.BoardName, pluginName, requeststest.Register(t, t.TempDir(), request))
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), plugin.Registered())
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()

	plugintest.Start(t, model)
	plugintest.Resize(t, model, 200, 30)

	if line := lineWith(model, request.Title); strings.Contains(line, "Plan for the first") {
		t.Fatalf("row: %q", line)
	}
}
