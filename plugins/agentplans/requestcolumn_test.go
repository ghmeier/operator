package agentplans

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
	"github.com/ghmeier/operator/plugins/requests"
	"github.com/ghmeier/operator/plugins/requests/requeststest"
)

type requestPlanFixture struct {
	request    requests.Request
	storefront doc
	billing    doc
	model      *plugin.Model
}

func newRequestPlanFixture(t *testing.T) requestPlanFixture {
	t.Helper()
	apl := installFakeApl(t, false)
	example := requestPlanFixture{
		request:    requests.Request{ID: "sc-123", URL: "https://example.test/story/123", Key: "sc-123", Repository: "acme/storefront", Title: "Retry failed payments"},
		storefront: doc{file: "plan/sc-123-retries.md", kind: "plan", title: "Retry payments", updated: "2026-11-12", body: "Retry from the checkout.\n"},
		billing:    doc{file: "plan/sc-123-retries.md", kind: "plan", title: "Retry payments", updated: "2026-11-11", body: "Retry from the invoice run.\n"},
	}
	storefront := apl.newCheckout(t, "storefront", example.storefront)
	billing := apl.newCheckout(t, "billing", example.billing)
	topLevel := fmt.Sprintf("plugins = [%q, %q]\n%s", requests.BoardName, pluginName, requeststest.Register(t, t.TempDir(), example.request))
	example.model = hostWithConfiguration(t, topLevel, plugin.Registered(), []string{storefront, billing}).Model()
	plugintest.Start(t, example.model)
	plugintest.Resize(t, example.model, 200, 30)
	return example
}

func TestPlanColumnOfARequestCountsTheDocumentsOfEveryCheckout(t *testing.T) {
	example := newRequestPlanFixture(t)

	line := lineWith(example.model, example.request.Title)

	if !strings.Contains(line, example.storefront.title+" +1") {
		t.Fatalf("row: %q", line)
	}
}

func TestPOnARequestOpensTheDocumentOfTheChosenRepositoryWhenTwoShareAFileName(t *testing.T) {
	example := newRequestPlanFixture(t)

	plugintest.Press(t, example.model, "P", "down", "enter")

	shown := strings.Join(screenLines(example.model), "\n")
	if !strings.Contains(shown, strings.TrimSpace(example.billing.body)) {
		t.Fatalf("screen:\n%s", shown)
	}
}

func TestPlanColumnOfARequestPutsADocumentThatOnlyMentionsItAfterTheOneNamedForIt(t *testing.T) {
	apl := installFakeApl(t, false)
	request := requests.Request{ID: "sc-123", URL: "https://example.test/story/123", Key: "sc-123", Title: "Retry failed payments"}
	named := doc{file: "plan/sc-123-retries.md", kind: "plan", title: "Retry payments", updated: "2026-11-11"}
	mentioning := doc{file: "research/providers.md", kind: "research", title: "Compare providers", updated: "2026-11-12", body: "Found while planning " + request.ID + ".\n"}
	unrelated := doc{file: "plan/exports.md", kind: "plan", title: "Fix exports", updated: "2026-11-13", body: "Export every row.\n"}
	checkout := apl.newCheckout(t, "storefront", named, mentioning, unrelated)
	topLevel := fmt.Sprintf("plugins = [%q, %q]\n%s", requests.BoardName, pluginName, requeststest.Register(t, t.TempDir(), request))
	model := hostWithConfiguration(t, topLevel, plugin.Registered(), []string{checkout}).Model()

	plugintest.Start(t, model)
	plugintest.Resize(t, model, 200, 30)

	if line := lineWith(model, request.Title); !strings.Contains(line, named.title+" +1") {
		t.Fatalf("row: %q", line)
	}
}

func TestPlanColumnOfARequestIsClearedWithoutAnyCheckout(t *testing.T) {
	request := requests.Request{ID: "sc-123", URL: "https://example.test/story/123"}

	linked, err := fetchDocsAbout(nil, []requests.Request{request}, newDocumentRequests())()

	if _, cleared := linked[requests.Row{Request: request}.Key()]; err != nil || !cleared {
		t.Fatalf("linked = %v, error = %v, expected an empty entry for the request", linked, err)
	}
}
