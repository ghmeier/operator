package githubissues

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/requests"
)

const listedIssue = `[{"number":12,"title":"Export drops rows","body":"The last page is missing.","url":"https://example.test/issues/12","assignees":[{"login":"pat"},{"login":"sam-example"}],"labels":[{"name":"billing"}],"updatedAt":"2026-11-10T12:00:00Z"}]`

func stubShell(t *testing.T, respond func(repository string) ([]byte, error)) func() []string {
	t.Helper()
	var mutex sync.Mutex
	var commands []string
	original := shell.Run
	shell.Run = func(arguments ...string) ([]byte, error) {
		mutex.Lock()
		defer mutex.Unlock()
		commands = append(commands, strings.Join(arguments, " "))
		return respond(arguments[slices.Index(arguments, "-R")+1])
	}
	t.Cleanup(func() { shell.Run = original })
	return func() []string {
		slices.Sort(commands)
		return commands
	}
}

func TestListingsRunsOneNarrowedCommandForEachSource(t *testing.T) {
	commands := stubShell(t, func(repository string) ([]byte, error) {
		if repository == "acme/billing" {
			return []byte("[]"), nil
		}
		return []byte(listedIssue), nil
	})
	provider := &provider{sources: []requests.Source{{Repository: "acme/storefront", Search: "label:bug"}, {Repository: "acme/billing"}}}

	listings := provider.Listings()

	expected := []requests.Listing{{Requests: []requests.Request{{
		ID: "acme/storefront#12", URL: "https://example.test/issues/12", Key: "issue-12", KeyRepository: "acme/storefront", ShortID: "#12", Repository: "acme/storefront",
		Title: "Export drops rows", Body: "The last page is missing.", Status: "open", Owners: []string{"pat", "sam-example"}, Labels: []string{"billing"}, Updated: time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC),
	}}}, {Requests: []requests.Request{}}}
	if !reflect.DeepEqual(listings, expected) {
		t.Fatalf("listings = %+v", listings)
	}
	const listing = " --state open --limit 200 --json number,title,body,url,assignees,labels,updatedAt"
	ran := []string{"gh issue list -R acme/billing" + listing, "gh issue list -R acme/storefront" + listing + " --search label:bug"}
	if got := commands(); !slices.Equal(got, ran) {
		t.Fatalf("ran = %q", got)
	}
}

func TestListingsNamesTheRepositoryOfASourceThatFailsAndKeepsTheOthers(t *testing.T) {
	stubShell(t, func(repository string) ([]byte, error) {
		if repository == "acme/billing" {
			return nil, errors.New("not found")
		}
		return []byte(listedIssue), nil
	})
	provider := &provider{sources: []requests.Source{{Repository: "acme/storefront"}, {Repository: "acme/billing"}}}

	listings := provider.Listings()

	if len(listings[0].Requests) != 1 || listings[0].Err != nil || listings[1].Err == nil || listings[1].Err.Error() != "acme/billing: not found" {
		t.Fatalf("listings = %+v", listings)
	}
}

func TestChecksReportOnceEachRepositoryThatCanAndCannotBeRead(t *testing.T) {
	commands := stubShell(t, func(repository string) ([]byte, error) {
		if repository == "acme/billing" {
			return nil, errors.New("not found")
		}
		return []byte("[]"), nil
	})
	provider := &provider{sources: []requests.Source{{Repository: "acme/storefront"}, {Repository: "acme/billing"}, {Repository: "acme/storefront", Search: "label:bug"}}}

	findings := provider.Checks()[0].Run()

	if len(findings) != 2 || findings[0].Severity != plugin.Passed || findings[1].Severity != plugin.Problem || !strings.Contains(findings[1].Text, "acme/billing") {
		t.Fatalf("findings = %+v", findings)
	}
	if ran := commands(); len(ran) != 2 || ran[0] != "gh issue list -R acme/billing --limit 1 --json number" {
		t.Fatalf("ran = %q", ran)
	}
}

func TestSettingsReadSourcesAndRejectWhatCannotBeListed(t *testing.T) {
	const entry = "[[github_issues.sources]]\nrepository = \"acme/storefront\"\n"
	cases := []struct {
		name    string
		text    string
		failure string
	}{
		{name: "one repository searched two ways", text: entry + entry + "search = \"label:bug\""},
		{name: "no owner", text: entry + "[[github_issues.sources]]\nrepository = \"storefront\"", failure: `[github_issues] sources entry 2: repository must be written as "owner/name", not "storefront"`},
		{name: "the same pair twice", text: entry + entry, failure: "[github_issues] sources entry 2 has the same repository and search as entry 1"},
		{name: "the single-repository form", text: "[github_issues]\nrepositories = [\"acme/storefront\"]", failure: `unknown key "repositories"`},
		{name: "an unknown key in a source", text: entry + "serach = \"x\"", failure: `unknown key "sources.serach"`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			file := configtest.Load(t, test.text+"\n")

			loaded, err := newProvider(file.Section, configtest.RepositoryNames(file))

			if test.failure != "" {
				if err == nil || !strings.Contains(err.Error(), test.failure) {
					t.Fatalf("error = %v, expected one containing %q", err, test.failure)
				}
				return
			}
			if err != nil || len(loaded.sources) != 2 || loaded.sources[1].Search != "label:bug" {
				t.Fatalf("provider = %+v, error = %v", loaded, err)
			}
		})
	}
}

func TestProviderListsItsOwnSourcesOrElseEverySharedRepository(t *testing.T) {
	const shared = "repositories = [\"acme/storefront\", \"acme/billing\"]\n"
	const own = "[[github_issues.sources]]\nrepository = \"acme/website\"\nsearch = \"label:bug\"\n"
	cases := map[string]struct {
		text     string
		expected []requests.Source
	}{
		"shared only":     {shared, []requests.Source{{Repository: "acme/storefront"}, {Repository: "acme/billing"}}},
		"own over shared": {shared + own, []requests.Source{{Repository: "acme/website", Search: "label:bug"}}},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			file := configtest.Load(t, test.text)

			loaded, err := newProvider(file.Section, configtest.RepositoryNames(file))

			if err != nil || !reflect.DeepEqual(loaded.sources, test.expected) {
				t.Fatalf("provider = %+v, error = %v, expected %v", loaded, err, test.expected)
			}
		})
	}
}

func TestProviderRejectsHavingNothingToList(t *testing.T) {
	const shared = "repositories = [\"acme/storefront\"]\n"
	cases := map[string]struct{ text, message string }{
		"no repositories and no sources": {"[github_issues]\n", "set repositories at the top of the file, or add at least one [[github_issues.sources]]"},
		"an empty list of sources":       {shared + "[github_issues]\nsources = []\n", "be left out to use the top-level repositories"},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			file := configtest.Load(t, test.text)

			_, err := newProvider(file.Section, configtest.RepositoryNames(file))

			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("error = %v, expected one containing %q", err, test.message)
			}
		})
	}
}

func TestOnlyASharedRepositoryWithIssuesTurnedOffIsNotAnError(t *testing.T) {
	const repository = "acme/storefront"
	const disabled = "the '" + repository + "' repository has disabled issues"
	cases := map[string]struct {
		fromSharedRepositories bool
		failure                string
		passes                 bool
		prefix                 string
	}{
		"shared, issues turned off":     {fromSharedRepositories: true, failure: disabled, passes: true, prefix: "repositories: "},
		"own source, issues turned off": {failure: disabled, prefix: "[github_issues] sources: "},
		"shared, another failure":       {fromSharedRepositories: true, failure: "not found", prefix: "repositories: "},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			stubShell(t, func(string) ([]byte, error) { return nil, errors.New(test.failure) })
			provider := &provider{sources: []requests.Source{{Repository: repository}}, fromSharedRepositories: test.fromSharedRepositories}

			listing := provider.Listings()[0]
			finding := provider.Checks()[0].Run()[0]

			if (listing.Err == nil) != test.passes || len(listing.Requests) != 0 {
				t.Fatalf("listing = %+v", listing)
			}
			if (finding.Severity == plugin.Passed) != test.passes || !strings.HasPrefix(finding.Text, test.prefix) || !strings.Contains(finding.Text, repository) {
				t.Fatalf("finding = %+v", finding)
			}
		})
	}
}
