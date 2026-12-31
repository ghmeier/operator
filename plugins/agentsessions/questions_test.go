package agentsessions

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

var (
	permission = Question{Address: "permission", Text: "Allow Bash?", Detail: "command: make release", Options: []QuestionOption{{Label: "Allow once"}, {Label: "Refuse"}}, FreeText: true}
	sizes      = Question{Address: "sizes", Text: "Which sizes?", Options: []QuestionOption{{Label: "Small"}, {Label: "Medium"}, {Label: "Large"}}, Multiple: true, FreeText: true}
)

type questionFixture struct {
	*plugin.Model
	*fakeExchange
	clock *time.Time
}

func openQuestions(t *testing.T, questions ...Question) questionFixture {
	t.Helper()
	clock := plugintest.FreezeClock(t)
	fixture := newBoardFixture()
	session := fixture.workingOn("storefront-1", fixture.signIn)
	session.Status = StatusBlocked
	exchange := &fakeExchange{questions: map[string][]Question{session.ID: questions}}
	useExchange(t, exchange)
	model := fixture.start(t, &fakeProvider{sessions: []Session{session}})
	plugintest.Press(t, model, "tab", "a")
	return questionFixture{Model: model, fakeExchange: exchange, clock: clock}
}

func (fixture questionFixture) press(t *testing.T, keys ...string) {
	t.Helper()
	for _, key := range keys {
		*fixture.clock = fixture.clock.Add(settlingTime)
		screenLines(fixture.Model)
		plugintest.Press(t, fixture.Model, key)
	}
}

func TestEachQuestionGetsItsOwnReply(t *testing.T) {
	const written = "As big as a desk"
	last := sizes
	last.Address = "last"
	editorWrites(t, written)
	fixture := openQuestions(t, permission, sizes, last)
	if lineWith(fixture.Model, permission.Detail) == "" {
		t.Fatalf("screen = %q", screenLines(fixture.Model))
	}

	fixture.press(t, "1", "3", "2", "1", "2", "enter", "t")

	expected := []string{
		permission.Address + ": " + permission.Options[0].Label, sizes.Address + ": " + sizes.Options[0].Label + ", " + sizes.Options[2].Label, last.Address + ": " + written,
	}
	if !slices.Equal(fixture.replies, expected) {
		t.Fatalf("replies = %q, expected %q", fixture.replies, expected)
	}
}

func TestAHeldKeyDoesNotAnswerTheNextQuestion(t *testing.T) {
	next := permission
	next.Address = "next"
	fixture := openQuestions(t, permission, next)

	fixture.press(t, "1")
	for range 20 {
		*fixture.clock = fixture.clock.Add(settlingTime / 10)
		screenLines(fixture.Model)
		plugintest.Press(t, fixture.Model, "1")
	}

	if len(fixture.replies) != 1 {
		t.Fatalf("replies = %q", fixture.replies)
	}
}

func TestAnAnswerWrittenForAnEarlierQuestionIsNotSent(t *testing.T) {
	next := permission
	next.Address = "next"
	fixture := openQuestions(t, permission, next)
	var saveEditor func()
	original := plugin.RunEditor
	t.Cleanup(func() { plugin.RunEditor = original })
	plugin.RunEditor = func(path string, finished func(error) tea.Msg) tea.Cmd {
		saveEditor = func() {
			os.WriteFile(path, []byte("For the first one"), 0o600)
			plugintest.Send(t, fixture.Model, finished(nil))
		}
		return nil
	}

	fixture.press(t, "t", "1")
	saveEditor()

	if len(fixture.replies) != 1 {
		t.Fatalf("replies = %q", fixture.replies)
	}
}

func TestAnOptionIsChosenOnlyAfterTheEndWasOnScreen(t *testing.T) {
	long := permission
	long.Detail = strings.Repeat("echo\n", 100) + "rm -r build"
	fixture := openQuestions(t, long)

	fixture.press(t, "1")
	early := len(fixture.replies)
	fixture.press(t, "end", "1")

	if early != 0 || len(fixture.replies) != 1 {
		t.Fatalf("%d replies before the end was shown, %d after", early, len(fixture.replies))
	}
}

func TestAFailedAnswerShowsTheQuestionsAsTheyAreNowFromTheStart(t *testing.T) {
	long := permission
	long.Detail = strings.Repeat("echo\n", 100) + "rm -r build"
	renewed := long
	renewed.Address = "renewed"
	editorWrites(t, "Not this one")
	fixture := openQuestions(t, long)
	fixture.fails = func() {
		screenLines(fixture.Model)
		for session := range fixture.questions {
			fixture.questions[session] = []Question{renewed}
		}
	}

	fixture.press(t, "t")
	failure := lineWith(fixture.Model, "Not answered")
	fixture.press(t, "1")
	early := len(fixture.replies)
	fixture.press(t, "end", "1")

	if expected := []string{renewed.Address + ": " + renewed.Options[0].Label}; failure == "" || early != 0 || !slices.Equal(fixture.replies, expected) {
		t.Fatalf("failure = %q, %d replies before the end was shown, replies = %q", failure, early, fixture.replies)
	}
}

func TestAQuestionShowsCharactersThatWouldHideText(t *testing.T) {
	hiding := permission
	hiding.Detail = "echo \u202ehidden\rshown"

	fixture := openQuestions(t, hiding)

	if lineWith(fixture.Model, "echo <U+202E>hidden<U+000D>shown") == "" {
		t.Fatalf("screen = %q", screenLines(fixture.Model))
	}
}

func TestAnAnswerIsRecordedWithItsQuestionOnceItIsDelivered(t *testing.T) {
	fixture := newBoardFixture()
	fixture.noPullRequests = true
	session := fixture.workingOn("storefront-1", fixture.signIn)
	session.Status = StatusBlocked
	attempted := false
	exchange := &fakeExchange{questions: map[string][]Question{session.ID: {permission}}}
	exchange.fails = func() { attempted = true }
	useExchange(t, exchange)
	listener := &eventListener{}
	observed := plugintest.Observe(fixture.host(t, &fakeProvider{sessions: []Session{session}}, listener.plugin()).Model())
	program := plugintest.RunProgram(t, observed)
	program.Send(tea.WindowSizeMsg{Width: 200, Height: 30})
	observed.WaitForScreen(t, session.Name)
	program.Send(plugintest.KeyMessage("a"))
	observed.WaitForScreen(t, permission.Text)
	answer := "Not yet.\nRun the tests first."
	editorWrites(t, answer)
	program.Send(plugintest.KeyMessage("t"))
	observed.WaitForScreen(t, "Not answered")

	program.Send(plugintest.KeyMessage("t"))

	eventually(t, "the event", func() bool { return len(listener.received()) > 0 })
	events := listener.received()
	event := events[0]
	if !attempted || len(events) != 1 || event.Kind != EventSessionMessage || event.RowKey != "fake/"+session.ID || event.Actor != ActorPerson ||
		event.Summary != "to "+session.Name+": Not yet." || event.Detail != permission.Text+"\n\n"+permission.Detail+"\n\n"+answer {
		t.Fatalf("events = %+v", events)
	}
}
