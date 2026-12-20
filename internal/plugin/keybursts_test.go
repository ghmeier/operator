package plugin

import (
	"testing"

	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func TestBoardMovesTheCursorOncePerKeyOfAKeyBurst(t *testing.T) {
	rows := manyRows(5)
	model := modelForBoard(t, groceryBoard(newRowSource(rows...)))

	plugintest.Press(t, model, "jjj")

	if expected := rows[3].(fakeRow).name; selectedName(t, model) != expected {
		t.Fatalf("selected %q, expected %q", selectedName(t, model), expected)
	}
}

func TestScreenThatIsNotTypingReceivesAKeyBurstAsSeparateKeys(t *testing.T) {
	screen := &fakeScreen{title: "details"}
	model := modelForBoard(t, boardWithEffect(func(fakeRow) Effect { return Effect{Screen: screen} }))
	plugintest.Press(t, model, "x")

	plugintest.Press(t, model, "abc")

	if keys := screen.receivedKeys(); len(keys) != 3 || keys[0] != "a" || keys[1] != "b" || keys[2] != "c" {
		t.Fatalf("screen received %q", keys)
	}
}

func TestTypingScreenReceivesAKeyBurstAsOneMessage(t *testing.T) {
	screen := &fakeScreen{title: "details", typing: true}
	model := modelForBoard(t, boardWithEffect(func(fakeRow) Effect { return Effect{Screen: screen} }))
	plugintest.Press(t, model, "x")

	plugintest.Press(t, model, "abc")

	if keys := screen.receivedKeys(); len(keys) != 1 || keys[0] != "abc" {
		t.Fatalf("screen received %q", keys)
	}
}

func TestKeyBurstDropsTheKeysAfterOneThatAsksAQuestion(t *testing.T) {
	count := &counter{}
	model := modelForBoard(t, boardWithEffect(func(fakeRow) Effect { return Effect{Confirm: "Really?", Command: count.command} }))

	plugintest.Press(t, model, "xyy")

	if !model.asking() || count.runs != 0 {
		t.Fatalf("asking = %v, ran %d times", model.asking(), count.runs)
	}
}
