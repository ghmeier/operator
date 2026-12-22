package agentplans

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
	"github.com/ghmeier/operator/plugins/pullrequests"
	"github.com/ghmeier/operator/plugins/pullrequests/pullrequeststest"
)

func TestRowSurvivesBeingSavedAndRestored(t *testing.T) {
	apl := installFakeApl(t, false)
	loaded, err := loadSettingsFor(t, apl.newCheckout(t, "storefront", activePlan()))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := loaded.load()
	if err != nil || len(rows) == 0 {
		t.Fatalf("rows = %v, err = %v", rows, err)
	}
	saved, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}

	restored, err := board(loaded).Restore(saved)

	if err != nil || !reflect.DeepEqual(restored, rows) {
		t.Fatalf("restored = %+v, err = %v, expected %+v", restored, err, rows)
	}
}

func TestSavedPlanColumnValuesAreRestoredToTheTypeTheColumnDraws(t *testing.T) {
	linked := map[string]any{"https://example.test/pull/1": linkedDocs{
		{Repository: "storefront", Doc: Doc{File: "plan/sign-in.md", Type: "plan", Title: "Plan the sign-in form", Status: "active", Tags: []string{"auth"}, Links: []Link{{Branch: "feature/sign-in", Commit: "aaa"}}, PullRequestNumbers: []int{1}}},
	}}
	saved, err := json.Marshal(linked)
	if err != nil {
		t.Fatal(err)
	}

	restored, err := settings{}.pullRequestColumn().Restore(saved)

	if err != nil || !reflect.DeepEqual(restored, linked) {
		t.Fatalf("restored = %+v, err = %v, expected %+v", restored, err, linked)
	}
}

func TestPOpensADocumentFromAPlanColumnSavedWithoutItsRepository(t *testing.T) {
	example := newPlanFixture(t)
	example.first.body = "The saved body text.\n"
	example.checkout = example.apl.newCheckout(t, example.linked.Repository.Name, example.first)
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	pullRequestRows, err := json.Marshal([]pullrequests.Row{{PullRequest: example.linked}})
	if err != nil {
		t.Fatal(err)
	}
	documentRows, err := json.Marshal([]Row{{Repository: example.linked.Repository.Name, Doc: Doc{File: example.first.file}}})
	if err != nil {
		t.Fatal(err)
	}
	saved := fmt.Sprintf(`{"format":1,"boards":{%q:{"rows":%s,"columns":{%q:{%q:[{"File":%q,"Title":%q}]}}},%q:{"rows":%s}}}`,
		pullrequests.BoardName, pullRequestRows, planColumn, example.linked.URL, example.first.file, example.first.title, BoardName, documentRows)
	if err := os.MkdirAll(filepath.Join(state, "opr"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "opr", plugin.StateFileName("boards", "config.toml")), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	topLevel := fmt.Sprintf("plugins = [%q, %q]\n[pull_requests]\nprovider = %q\n", pullrequests.BoardName, pluginName,
		pullrequeststest.Register(t, &pullrequeststest.Provider{Source: example.linked.Repository, Open: []pullrequests.PullRequest{example.linked}}))
	model, err := hostWithConfiguration(t, topLevel, plugin.Registered(), []string{example.checkout}).InteractiveModel()
	if err != nil {
		t.Fatal(err)
	}
	plugintest.Resize(t, model, 200, 30)

	plugintest.Press(t, model, "P")

	if shown := strings.Join(screenLines(model), "\n"); !strings.Contains(shown, strings.TrimSpace(example.first.body)) {
		t.Fatalf("screen:\n%s", shown)
	}
}

func TestRestoredRowsFollowTheCurrentCheckoutsAndDropRepositoriesThatAreNoLongerConfigured(t *testing.T) {
	apl := installFakeApl(t, false)
	loaded, err := loadSettingsFor(t, apl.newCheckout(t, "storefront", activePlan()))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := loaded.load()
	if err != nil || len(rows) == 0 {
		t.Fatalf("rows = %v, err = %v", rows, err)
	}
	stale := rows[0].(Row)
	stale.Checkout = "/last-session/storefront"
	stale.Path = "/last-session/storefront/.apl/" + stale.Doc.File
	abandoned := stale
	abandoned.Repository = "abandoned"
	saved, err := json.Marshal([]plugin.Row{stale, abandoned})
	if err != nil {
		t.Fatal(err)
	}

	restored, err := board(loaded).Restore(saved)

	if err != nil || !reflect.DeepEqual(restored, rows[:1]) {
		t.Fatalf("restored = %+v, err = %v, expected %+v", restored, err, rows[:1])
	}
}

func TestRowsSavedBeforeDocumentsHeldLinksRestoreWithoutLinks(t *testing.T) {
	apl := installFakeApl(t, false)
	loaded, err := loadSettingsFor(t, apl.newCheckout(t, "storefront", activePlan()))
	if err != nil {
		t.Fatal(err)
	}
	saved := `[{"Repository":"storefront","Doc":{"File":"plan/sign-in.md","Type":"plan","Branches":["feature/sign-in"]}}]`

	restored, err := board(loaded).Restore([]byte(saved))

	if err != nil || len(restored) != 1 || len(restored[0].(Row).Doc.Links) != 0 {
		t.Fatalf("restored = %+v, err = %v", restored, err)
	}
}
