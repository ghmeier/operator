package agentsessions

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func openPrompt(t *testing.T, prompt Prompt) (*plugin.Model, *fakeExchange) {
	t.Helper()
	fixture := newBoardFixture()
	fixture.noPullRequests = true
	session := fixture.workingOn("storefront-1", fixture.signIn)
	session.Status = StatusBlocked
	exchange := &fakeExchange{prompts: map[string]*Prompt{session.ID: &prompt}}
	useExchange(t, exchange)
	model := fixture.start(t, &fakeProvider{sessions: []Session{session}})
	plugintest.Press(t, model, "a")
	return model, exchange
}

var permission = PromptQuestion{Text: "Allow Bash?", Detail: "command: make release", Options: []PromptOption{{Label: "Allow once"}, {Label: "Refuse"}}, FreeText: true}

func TestEachQuestionIsAnsweredInTurn(t *testing.T) {
	const written = "As big as a desk"
	sizes := PromptQuestion{Text: "Which sizes?", Options: []PromptOption{{Label: "Small"}, {Label: "Medium"}, {Label: "Large"}}, Multiple: true}
	editorWrites(t, written)
	model, exchange := openPrompt(t, Prompt{ID: "prompt-1", Questions: []PromptQuestion{permission, sizes, permission}})
	if lineWith(model, permission.Detail) == "" {
		t.Fatalf("screen = %q", screenLines(model))
	}

	for _, key := range []string{"1", "3", "2", "1", "2", "enter", "t"} {
		plugintest.Press(t, model, key)
		screenLines(model)
	}

	expected := []answeredPrompt{{"prompt-1", []string{permission.Options[0].Label, sizes.Options[0].Label + ", " + sizes.Options[2].Label, written}}}
	if !reflect.DeepEqual(exchange.answered, expected) {
		t.Fatalf("answered %+v, expected %+v", exchange.answered, expected)
	}
}

func TestAnOptionIsChosenOnlyAfterTheEndWasOnScreen(t *testing.T) {
	long := permission
	long.Detail = strings.Repeat("echo\n", 100) + "rm -r build"
	model, exchange := openPrompt(t, Prompt{ID: "prompt-1", Questions: []PromptQuestion{long}})

	screenLines(model)
	plugintest.Press(t, model, "1")
	early := len(exchange.answered)
	plugintest.Press(t, model, "end")
	screenLines(model)
	plugintest.Press(t, model, "1")

	if early != 0 || len(exchange.answered) != 1 {
		t.Fatalf("%d answers before the end was shown, %d after", early, len(exchange.answered))
	}
}

func TestAPromptShowsCharactersThatWouldHideText(t *testing.T) {
	hiding := permission
	hiding.Detail = "echo \u202ehidden\rshown"

	model, _ := openPrompt(t, Prompt{Questions: []PromptQuestion{hiding}})

	if lineWith(model, "echo <U+202E>hidden<U+000D>shown") == "" {
		t.Fatalf("screen = %q", screenLines(model))
	}
}
