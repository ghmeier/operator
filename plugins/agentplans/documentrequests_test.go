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

func TestRequestsColumnShowsTheRequestADocumentIsNamedForBeforeTheOnesItMentions(t *testing.T) {
	model, plan, named, mentioned := plansWithRequests(t)

	line := lineWith(model, plan.title)

	if !strings.Contains(line, named.ID+" "+mentioned.ShortID) {
		t.Fatalf("row: %q", line)
	}
}

func TestROnADocumentOpensTheChosenRequestOnTheRequestsTab(t *testing.T) {
	model, _, _, mentioned := plansWithRequests(t)

	plugintest.Press(t, model, "R", "down", "enter")

	shown := strings.Join(screenLines(model), "\n")
	if !strings.Contains(shown, mentioned.Body) {
		t.Fatalf("screen:\n%s", shown)
	}
}

func plansWithRequests(t *testing.T) (model *plugin.Model, plan doc, named, mentioned requests.Request) {
	t.Helper()
	apl := installFakeApl(t, false)
	named = requests.Request{ID: "sc-123", URL: "https://example.test/story/123", Key: "sc-123", Title: "Retry failed payments", Body: "Payments fail once."}
	mentioned = requests.Request{
		ID: "acme/storefront#12", URL: "https://example.test/issues/12", Key: "issue-12", KeyRepository: "acme/storefront", ShortID: "#12",
		Title: "Export drops rows", Body: "The last page is missing.",
	}
	plan = doc{file: "plan/sc-123-retries.md", kind: "plan", title: "Retry payments", updated: "2026-11-11", body: "Do " + mentioned.ShortID + " first.\n"}
	checkout := apl.newCheckout(t, "storefront", plan)
	topLevel := fmt.Sprintf("plugins = [%q, %q]\n%s", pluginName, requests.BoardName, requeststest.Register(t, t.TempDir(), mentioned, named))
	model = hostWithConfiguration(t, topLevel, plugin.Registered(), []string{checkout}).Model()
	plugintest.Start(t, model)
	plugintest.Resize(t, model, 200, 30)
	return model, plan, named, mentioned
}
