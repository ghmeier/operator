package agentsessions

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
	"github.com/ghmeier/operator/plugins/agentplans"
	"github.com/ghmeier/operator/plugins/agentplans/agentplanstest"
)

const samplePlan = "plan/2026-11-25-sign-in.md"

func planFixture(t *testing.T) boardFixture {
	t.Helper()
	_, settings := agentplanstest.List(t, agentplanstest.Plan{File: samplePlan, Title: "Plan the sign-in form", Updated: "2026-11-25"})
	fixture := newBoardFixture()
	fixture.planSettings = settings
	return fixture
}

func startOnPlans(t *testing.T, fixture boardFixture, provider *fakeProvider) *plugin.Model {
	t.Helper()
	model := fixture.start(t, provider)
	plugintest.Press(t, model, "tab")
	return model
}

func mentioningPlan(name, repository string) Session {
	session := onBranch(name, repository, "main")
	session.Documents = []DocumentReference{{File: samplePlan}}
	return session
}

func TestSessionColumnMarksThePlanThatASessionInTheSameRepositoryHasMentioned(t *testing.T) {
	fixture := planFixture(t)
	session := mentioningPlan("storefront-1", fixture.source.Name)

	model := startOnPlans(t, fixture, &fakeProvider{sessions: []Session{session}})

	if line := lineWith(model, "Plan the sign-in form"); !strings.Contains(line, defaultMark) {
		t.Fatalf("line = %q, expected the mark", line)
	}
}

func TestSessionColumnIgnoresASessionThatMentionedThePlanFromAnotherRepository(t *testing.T) {
	fixture := planFixture(t)
	session := mentioningPlan("warehouse-1", "warehouse")

	model := startOnPlans(t, fixture, &fakeProvider{sessions: []Session{session}})

	if line := lineWith(model, "Plan the sign-in form"); line == "" || strings.Contains(line, defaultMark) {
		t.Fatalf("line = %q, expected the plan without the session", line)
	}
}

func TestMessageActionOnAPlanSendsTheEditedTextToTheSession(t *testing.T) {
	fixture := planFixture(t)
	session := mentioningPlan("storefront-1", fixture.source.Name)
	provider := &fakeProvider{sessions: []Session{session}}
	model := startOnPlans(t, fixture, provider)
	edited := fmt.Sprintf("About plan: Plan the sign-in form\nFile: .apl/%s\nRepository: %s\nStatus: active\n\nPlease cover password resets.", samplePlan, fixture.source.Name)
	editor := editorWrites(t, edited)

	plugintest.Press(t, model, "c")

	if len(provider.sent) != 1 || provider.sent[0].session.ID != session.ID || provider.sent[0].text != edited {
		t.Fatalf("sent = %+v, expected %q to %s", provider.sent, edited, session.Name)
	}
	if opened := strings.TrimSuffix(editor.opened[0], "\n\n"); opened != strings.Split(edited, "\n\n")[0] {
		t.Fatalf("editor opened with %q", editor.opened[0])
	}
}

func TestWorksOnDocumentGoesByTheDocumentsOwnRepository(t *testing.T) {
	row := agentplans.Row{Repository: "storefront", Doc: agentplans.Doc{File: samplePlan}}
	for name, test := range map[string]struct {
		session  string
		document string
		expected bool
	}{
		"a local checkout":            {session: "storefront", expected: true},
		"a full repository name":      {session: "acme/storefront", expected: true},
		"a document elsewhere":        {session: "acme/storefront", document: "acme/billing"},
		"a session working elsewhere": {session: "acme/billing", document: "acme/storefront", expected: true},
	} {
		t.Run(name, func(t *testing.T) {
			session := Session{Repository: test.session, Documents: []DocumentReference{{Repository: test.document, File: samplePlan}}}
			if found := worksOnDocument(session, row); found != test.expected {
				t.Fatalf("works on it = %v", found)
			}
		})
	}
}
