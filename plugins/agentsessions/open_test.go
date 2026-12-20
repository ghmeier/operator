package agentsessions

import (
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func TestOpenSessionOpensThePageOfTheSessionAndIsOfferedOnlyForASessionWithAPage(t *testing.T) {
	fixture := newBoardFixture()
	session := fixture.mentioning("storefront-1", fixture.signIn)
	session.URL = "https://agents.test/41"
	withoutPage := fixture.mentioning("storefront-2", fixture.tidy)
	model := fixture.start(t, &fakeProvider{sessions: []Session{session, withoutPage}})
	commands := recordWindowCommands(t)

	if help := helpLine(model); !strings.Contains(help, "open session") {
		t.Fatalf("help = %q", help)
	}
	plugintest.Press(t, model, "s")

	if ran := commands.all(); len(ran) != 1 || !slices.Contains(ran[0], session.URL) {
		t.Fatalf("ran = %q", ran)
	}
	plugintest.Press(t, model, "down")
	if help := helpLine(model); !strings.Contains(help, "message session") || strings.Contains(help, "open session") {
		t.Fatalf("help = %q", help)
	}
}
