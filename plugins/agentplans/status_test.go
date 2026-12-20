package agentplans

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func activePlan() doc {
	return doc{file: "plan/active.md", kind: "plan", title: "Active plan", status: "active", updated: "2026-11-12"}
}

func (apl *fakeApl) checkoutAt(path string) checkout {
	return checkout{name: "storefront", path: path, documents: apl}
}

func (apl *fakeApl) callsTo(subcommand string) []call {
	apl.mutex.Lock()
	defer apl.mutex.Unlock()
	var matching []call
	for _, received := range apl.calls {
		if received.arguments[0] == subcommand {
			matching = append(matching, received)
		}
	}
	return matching
}

func (apl *fakeApl) aplCalls() []call {
	apl.mutex.Lock()
	defer apl.mutex.Unlock()
	var matching []call
	for _, received := range apl.calls {
		if received.arguments[0] != "git" {
			matching = append(matching, received)
		}
	}
	return matching
}

func (apl *fakeApl) setCalls() []call { return apl.callsTo("set") }

func (apl *fakeApl) loadCount() int { return len(apl.callsTo("ls")) }

func statusText(model *plugin.Model) string {
	lines := screenLines(model)
	return lines[len(lines)-2]
}

func TestRowStatusesComeFromAplTypesForTheDocumentsType(t *testing.T) {
	apl := installFakeApl(t, false)
	path := apl.newCheckout(t, "storefront",
		doc{file: "plan/p.md", kind: "plan", updated: "2026-11-12"},
		doc{file: "handoff/h.md", kind: "handoff", updated: "2026-11-11"},
		doc{file: "note/n.md", kind: "note", updated: "2026-11-10"})

	rows, err := apl.checkoutAt(path).rows(nil)

	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rows[0].Statuses, []string{"draft", "active", "completed", "archived"}) ||
		!reflect.DeepEqual(rows[1].Statuses, []string{"open", "picked-up", "closed"}) || len(rows[2].Statuses) != 0 {
		t.Fatalf("statuses = %v, %v and %v", rows[0].Statuses, rows[1].Statuses, rows[2].Statuses)
	}
	expected := call{directory: path, arguments: []string{"types"}}
	if calls := apl.aplCalls(); len(calls) != 2 || !reflect.DeepEqual(calls[1], expected) {
		t.Fatalf("calls = %v, expected apl types to run once after apl ls in %s", calls, path)
	}
}

func TestLoadStillListsDocumentsWhenAplTypesCannotBeRead(t *testing.T) {
	apl := installFakeApl(t, false)
	apl.typesError = errors.New("cannot read the output of apl types")
	path := apl.newCheckout(t, "storefront", activePlan())

	rows, err := apl.checkoutAt(path).rows(nil)

	if err != nil || len(rows) != 1 || len(rows[0].Statuses) != 0 {
		t.Fatalf("rows = %v, error = %v", rows, err)
	}
}

func TestStatusKeyAsksForTheStatusesOfTheDocumentsType(t *testing.T) {
	apl := installFakeApl(t, false)
	model := startedModel(t, apl.newCheckout(t, "storefront", activePlan()))

	plugintest.Press(t, model, "s")

	expected := "Status of plan/active.md  d draft  a active  c completed  r archived  esc cancel"
	if status := statusText(model); status != expected {
		t.Fatalf("status line = %q, expected %q", status, expected)
	}
}

func TestPickingAnotherStatusRunsAplSetInTheDocumentsCheckoutAndRefreshes(t *testing.T) {
	apl := installFakeApl(t, false)
	storefront := apl.newCheckout(t, "storefront", activePlan())
	warehouse := apl.newCheckout(t, "warehouse", doc{file: "plan/other.md", kind: "plan", title: "Warehouse plan", status: "draft", updated: "2026-11-01"})
	model := startedModel(t, storefront, warehouse)
	loadsBefore := apl.loadCount()

	plugintest.Press(t, model, "s", "c")

	expected := []call{{directory: storefront, arguments: []string{"set", "plan/active.md", "completed"}}}
	if !reflect.DeepEqual(apl.setCalls(), expected) {
		t.Fatalf("set calls = %v, expected %v", apl.setCalls(), expected)
	}
	if apl.loadCount() <= loadsBefore {
		t.Fatalf("the board was not reloaded")
	}
}

func TestPickingTheStatusInTheOtherCheckoutRunsInThatCheckout(t *testing.T) {
	apl := installFakeApl(t, false)
	storefront := apl.newCheckout(t, "storefront", activePlan())
	warehouse := apl.newCheckout(t, "warehouse", doc{file: "plan/other.md", kind: "plan", title: "Warehouse plan", status: "draft", updated: "2026-11-01"})
	model := startedModel(t, storefront, warehouse)

	plugintest.Press(t, model, "down", "s", "a")

	expected := []call{{directory: warehouse, arguments: []string{"set", "plan/other.md", "active"}}}
	if !reflect.DeepEqual(apl.setCalls(), expected) {
		t.Fatalf("set calls = %v, expected %v", apl.setCalls(), expected)
	}
}

func TestPickingTheCurrentStatusRunsNothingAndSaysSo(t *testing.T) {
	apl := installFakeApl(t, false)
	example := activePlan()
	model := startedModel(t, apl.newCheckout(t, "storefront", example))
	loadsBefore := apl.loadCount()

	plugintest.Press(t, model, "s", "a")

	if len(apl.setCalls()) != 0 || apl.loadCount() != loadsBefore {
		t.Fatalf("set calls = %v, reloads = %d", apl.setCalls(), apl.loadCount()-loadsBefore)
	}
	if status := statusText(model); !strings.Contains(status, example.file) || !strings.Contains(status, "already has the status "+example.status) {
		t.Fatalf("status line = %q", status)
	}
}

func TestStatusKeyOnATypeWithoutStatusesShowsANoticeAndRunsNothing(t *testing.T) {
	apl := installFakeApl(t, false)
	apl.statuses = map[string][]string{"plan": {}}
	model := startedModel(t, apl.newCheckout(t, "storefront", activePlan()))

	plugintest.Press(t, model, "s")
	status := statusText(model)
	plugintest.Press(t, model, "d")

	if !strings.Contains(status, "plan docs have no statuses to choose from") {
		t.Fatalf("status line = %q", status)
	}
	if len(apl.setCalls()) != 0 {
		t.Fatalf("set calls = %v", apl.setCalls())
	}
}

func TestStatusChangeFailureShowsTheErrorTheDocumentsProviderReturned(t *testing.T) {
	apl := installFakeApl(t, false)
	apl.setError = errors.New("Invalid status")
	model := startedModel(t, apl.newCheckout(t, "storefront", activePlan()))

	plugintest.Press(t, model, "s", "d")

	if status := statusText(model); !strings.Contains(status, "Failed: "+apl.setError.Error()) {
		t.Fatalf("status line = %q", status)
	}
}

func TestStatusKeyOnTheDocumentScreenAsksTheSameChoiceAndRunsAplSet(t *testing.T) {
	apl := installFakeApl(t, false)
	checkoutPath := apl.newCheckout(t, "storefront", activePlan())
	model := startedModel(t, checkoutPath)
	plugintest.Press(t, model, "enter")

	plugintest.Press(t, model, "s")
	asked := screenLines(model)
	plugintest.Press(t, model, "d")

	if question := asked[len(asked)-2]; !strings.Contains(question, "Status of plan/active.md  d draft  a active") {
		t.Fatalf("status line = %q", question)
	}
	expected := []call{{directory: checkoutPath, arguments: []string{"set", "plan/active.md", "draft"}}}
	if !reflect.DeepEqual(apl.setCalls(), expected) {
		t.Fatalf("set calls = %v, expected %v", apl.setCalls(), expected)
	}
}

func TestStatusOptionsKeyEachStatusByItsFirstLetterNotTakenByAnEarlierOne(t *testing.T) {
	options := statusOptions([]string{"draft", "dormant", "done", "-"})

	keys := make([]string, len(options))
	for index, option := range options {
		keys[index] = option.Key
	}
	if expected := []string{"d", "o", "n", ""}; !reflect.DeepEqual(keys, expected) {
		t.Fatalf("keys = %q, expected %q", keys, expected)
	}
}
