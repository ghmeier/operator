package github

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

func newProviderFromText(t *testing.T, text string) (pullrequests.Provider, error) {
	t.Helper()
	file := configtest.Load(t, text)
	return newProvider(file.Section, configtest.RepositoryNames(file))
}

func assertRejected(t *testing.T, text, expected string) {
	t.Helper()
	_, err := newProviderFromText(t, text)
	if err == nil || !containsAll(err.Error(), expected) {
		t.Fatalf("error = %v, expected it to contain %q", err, expected)
	}
}

func TestProviderReadsItsSettingsFromTheGithubSection(t *testing.T) {
	result, err := newProviderFromText(t, fmt.Sprintf(`
[github]
repositories = [%q, %q]
review_team = %q
search = %q
ignored_statuses = ["release-freeze", "approvals", "approvals"]
`, storefront.FullName(), partners.FullName(), reviewTeamName, mine))

	if err != nil {
		t.Fatal(err)
	}
	if expected := []pullrequests.Repository{storefront, partners}; !reflect.DeepEqual(result.Repositories(), expected) {
		t.Fatalf("repositories = %v, expected %v", result.Repositories(), expected)
	}
	if result.ReviewTeam() != reviewTeamName {
		t.Fatalf("review team = %q, expected %q", result.ReviewTeam(), reviewTeamName)
	}
	if github := result.(*provider); github.search != mine {
		t.Fatalf("search = %q", github.search)
	}

	if expected := []string{"approvals", "release-freeze"}; !reflect.DeepEqual(result.(*provider).ignoredStatuses, expected) {
		t.Fatalf("ignored statuses = %v, expected %v", result.(*provider).ignoredStatuses, expected)
	}

	withoutTeam, err := newProviderFromText(t, fmt.Sprintf("[github]\nrepositories = [%q]\n", storefront.FullName()))

	if err != nil || withoutTeam.ReviewTeam() != "" {
		t.Fatalf("review team = %q, err = %v", withoutTeam.ReviewTeam(), err)
	}
}

func TestProviderListsItsOwnRepositoriesInPlaceOfTheSharedOnes(t *testing.T) {
	shared := fmt.Sprintf("repositories = [%q]\n", storefront.FullName())
	own := fmt.Sprintf("[github]\nrepositories = [%q]\n", partners.FullName())
	cases := map[string]struct {
		text     string
		expected []pullrequests.Repository
	}{
		"shared only":     {shared, []pullrequests.Repository{storefront}},
		"own over shared": {shared + own, []pullrequests.Repository{partners}},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			result, err := newProviderFromText(t, test.text)

			if err != nil || !reflect.DeepEqual(result.Repositories(), test.expected) {
				t.Fatalf("provider = %+v, err = %v, expected %v", result, err, test.expected)
			}
		})
	}
}

func TestProviderSaysWhetherItListsItsOwnRepositories(t *testing.T) {
	cases := map[string]bool{
		"repositories = [\"acme/storefront\"]\n":           false,
		"[github]\nrepositories = [\"acme/storefront\"]\n": true,
	}

	for text, expected := range cases {
		result, err := newProviderFromText(t, text)

		if err != nil || result.(*provider).ListsItsOwnRepositories() != expected {
			t.Fatalf("%q: own list is not %v, error = %v", text, expected, err)
		}
	}
}

func TestProviderRejectsHavingNoRepositoriesToList(t *testing.T) {
	shared := fmt.Sprintf("repositories = [%q]\n", storefront.FullName())
	cases := map[string]struct{ text, message string }{
		"neither list":      {"[github]\n", "set repositories at the top of the file, or [github] repositories"},
		"an empty own list": {shared + "[github]\nrepositories = []\n", "be left out to use the top-level repositories"},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			assertRejected(t, test.text, test.message)
		})
	}
}

func TestProviderRejectsRepositoriesNotWrittenAsOwnerSlashName(t *testing.T) {
	for _, entry := range []string{"storefront", "acme/", "/storefront", "a/b/c", `a/b"c`, "a/b c"} {
		assertRejected(t, fmt.Sprintf("[github]\nrepositories = [%q]\n", entry), fmt.Sprintf("%q", entry))
	}
}

func TestProviderRejectsARepositoryListedTwice(t *testing.T) {
	assertRejected(t, "[github]\nrepositories = [\"a/b\", \"a/b\"]\n", "more than once")
}

func TestProviderAcceptsTheSameNameUnderTwoOwners(t *testing.T) {
	result, err := newProviderFromText(t, "[github]\nrepositories = [\"First/shared\", \"Second/shared\"]\n")

	if err != nil || len(result.Repositories()) != 2 {
		t.Fatalf("repositories = %v, err = %v", result.Repositories(), err)
	}
}

func TestProviderRejectsAnUnknownKeyNamingTheSectionAndTheKey(t *testing.T) {
	assertRejected(t, "[github]\nrepositories = [\"a/b\"]\nreview_teem = \"engineering\"\n", "[github] unknown key \"review_teem\"")
}

func TestGithubRegistersItselfUnderTheNameTheConfigurationUses(t *testing.T) {
	file := configtest.Load(t, fmt.Sprintf("[github]\nrepositories = [%q]\n", storefront.FullName()))

	result, err := pullrequests.NewProvider("github", file.Section, nil)

	if err != nil || !reflect.DeepEqual(result.Repositories(), []pullrequests.Repository{storefront}) {
		t.Fatalf("repositories = %v, err = %v", result.Repositories(), err)
	}
}
