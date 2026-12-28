package shortcut

import (
	"errors"
	"os/exec"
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

const stories = `{"total":2,"next":null,"data":[
{"id":123,"app_url":"https://example.test/story/123","name":"Retry payments","description":"Retry **twice**.","story_type":"bug","workflow_state_id":500000020,"owner_ids":["named","departed","handle-only"],"labels":[{"name":"billing"}],"updated_at":"2026-12-01T10:00:00Z","formatted_vcs_branch_name":"someone/sc-123/retry"},
{"id":124,"app_url":"https://example.test/story/124","name":"Add export","description":null,"story_type":"feature","workflow_state_id":7,"labels":[],"updated_at":null,"formatted_vcs_branch_name":null}]}`

const workflows = `[{"name":"Engineering","states":[{"id":500000020,"name":"In Progress"}]}]`

const members = `[{"id":"handle-only","profile":{"name":"","mention_name":"sam"}},{"id":"named","profile":{"name":"Pat Example","mention_name":"pat"}}]`

func stubShell(t *testing.T, respond func(arguments []string) ([]byte, error)) func() []string {
	t.Helper()
	var mutex sync.Mutex
	var commands []string
	original := shell.Run
	shell.Run = func(arguments ...string) ([]byte, error) {
		mutex.Lock()
		defer mutex.Unlock()
		commands = append(commands, strings.Join(arguments, " "))
		return respond(arguments)
	}
	t.Cleanup(func() { shell.Run = original })
	return func() []string {
		slices.Sort(commands)
		return commands
	}
}

func answer(search string) func(arguments []string) ([]byte, error) {
	return func(arguments []string) ([]byte, error) {
		switch arguments[2] {
		case "/workflows":
			return []byte(workflows), nil
		case "/members":
			return []byte(members), nil
		}
		return []byte(search), nil
	}
}

var storefrontSource = []requests.Source{{Repository: "acme/storefront", Search: "team:storefront !is:done"}}

func TestListingsReadsStoriesAndNamesTheirWorkflowStatesAndOwners(t *testing.T) {
	stubShell(t, answer(stories))
	provider := &provider{sources: storefrontSource}

	listings := provider.Listings()

	expected := []requests.Listing{{Requests: []requests.Request{
		{
			ID: "sc-123", URL: "https://example.test/story/123", Key: "sc-123", Repository: "acme/storefront", Branch: "someone/sc-123/retry",
			Title: "Retry payments", Body: "Retry **twice**.", Type: "bug", Status: "In Progress", Owners: []string{"Pat Example", "sam"}, Labels: []string{"billing"}, Updated: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		},
		{ID: "sc-124", URL: "https://example.test/story/124", Key: "sc-124", Repository: "acme/storefront", Title: "Add export", Type: "feature"},
	}}}
	if !reflect.DeepEqual(listings, expected) {
		t.Fatalf("listings = %+v", listings)
	}
}

func TestListingsSearchesEachSourceForItsRepositoryAndReadsTheWorkflowsAndMembersOnce(t *testing.T) {
	commands := stubShell(t, answer(stories))
	provider := &provider{sources: append(slices.Clone(storefrontSource), requests.Source{Repository: "acme/billing", Search: "label:billing"})}

	listings := provider.Listings()

	if listings[0].Requests[0].Repository != "acme/storefront" || listings[1].Requests[0].Repository != "acme/billing" {
		t.Fatalf("listings = %+v", listings)
	}
	const search = "short api /search/stories -f page_size=250 -f query="
	ran := []string{"short api /members", search + "label:billing", search + "team:storefront !is:done", "short api /workflows"}
	if got := commands(); !slices.Equal(got, ran) {
		t.Fatalf("ran = %q", got)
	}
}

func TestListingsFailsTheSourceWhoseAnswerHasNoStoriesAndKeepsTheOthers(t *testing.T) {
	stubShell(t, func(arguments []string) ([]byte, error) {
		if arguments[len(arguments)-1] == "query=label:billing" {
			return []byte(`{"message":"Unauthorized"}`), nil
		}
		return answer(stories)(arguments)
	})
	provider := &provider{sources: append(slices.Clone(storefrontSource), requests.Source{Repository: "acme/billing", Search: "label:billing"})}

	listings := provider.Listings()

	if listings[0].Err != nil || len(listings[0].Requests) != 2 || listings[1].Err == nil || !strings.HasPrefix(listings[1].Err.Error(), "acme/billing: ") {
		t.Fatalf("listings = %+v", listings)
	}
}

func TestListingsFailsEverySourceWhenTheMembersCannotBeRead(t *testing.T) {
	stubShell(t, func(arguments []string) ([]byte, error) {
		if arguments[2] == "/members" {
			return nil, errors.New("Unauthorized")
		}
		return answer(stories)(arguments)
	})
	provider := &provider{sources: append(slices.Clone(storefrontSource), requests.Source{Repository: "acme/billing", Search: "label:billing"})}

	listings := provider.Listings()

	for _, listing := range listings {
		if listing.Err == nil || len(listing.Requests) != 0 {
			t.Fatalf("listings = %+v", listings)
		}
	}
}

func TestListingsSaysHowToInstallShortWhenItIsMissing(t *testing.T) {
	stubShell(t, func([]string) ([]byte, error) { return nil, &exec.Error{Name: "short", Err: exec.ErrNotFound} })
	provider := &provider{sources: storefrontSource}

	err := provider.Listings()[0].Err

	if !errors.Is(err, exec.ErrNotFound) || !strings.Contains(err.Error(), "npm install -g @shortcut-cli/shortcut-cli") || !strings.Contains(err.Error(), "short install") {
		t.Fatalf("error = %v", err)
	}
}

func TestChecksReportThatShortCannotReadTheWorkspace(t *testing.T) {
	originalLookPath := shell.LookPath
	shell.LookPath = func(program string) (string, error) { return program, nil }
	t.Cleanup(func() { shell.LookPath = originalLookPath })
	stubShell(t, func([]string) ([]byte, error) { return nil, errors.New("Unauthorized") })

	findings := (&provider{}).Checks()[0].Run()

	if last := findings[len(findings)-1]; last.Severity != plugin.Problem || !strings.Contains(last.Text, "Unauthorized") {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestSettingsReadSourcesDefaultingEachSearchAndRejectWhatCannotBeListed(t *testing.T) {
	const entry = "[[shortcut.sources]]\nrepository = \"acme/storefront\"\n"
	cases := []struct {
		name     string
		text     string
		searches []string
		failure  string
	}{
		{name: "one repository searched two ways", text: entry + entry + "search = \"team:storefront\"", searches: []string{"!is:done !is:archived", "team:storefront"}},
		{name: "no sources", text: "[shortcut]", failure: "[shortcut] sources is required"},
		{name: "no repository", text: "[[shortcut.sources]]\nsearch = \"x\"", failure: "[shortcut] sources entry 1: repository must be written"},
		{name: "the default written out", text: entry + entry + "search = \"!is:done !is:archived\"", failure: "[shortcut] sources entry 2 has the same repository and search as entry 1"},
		{name: "the single-repository form", text: "[shortcut]\nrepository = \"acme/storefront\"", failure: `unknown key "repository"`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			file := configtest.Load(t, test.text+"\n")

			loaded, err := newProvider(file.Section)

			if test.failure != "" {
				if err == nil || !strings.Contains(err.Error(), test.failure) {
					t.Fatalf("error = %v, expected one containing %q", err, test.failure)
				}
				return
			}
			var searches []string
			for _, source := range loaded.sources {
				searches = append(searches, source.Search)
			}
			if err != nil || !slices.Equal(searches, test.searches) {
				t.Fatalf("searches = %q, error = %v", searches, err)
			}
		})
	}
}
