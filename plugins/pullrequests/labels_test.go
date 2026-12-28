package pullrequests

import (
	"slices"
	"testing"
	"time"
)

func TestLabelMenuListsRepositoryAndOwnLabelsMarkingTheAppliedOnes(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[2].Labels = []string{"bug", "legacy"}
	pr := provider.pullRequest(3)
	model := loadedBoardWith(t, provider)

	press(t, model, "down", "down", "L")

	expected := []string{appliedLabelMark + "bug", "docs", appliedLabelMark + "legacy", "needs design"}
	if options := menuOptions(model, "Label "+pr.Label()); !slices.Equal(options, expected) {
		t.Fatalf("options = %v, expected %v", options, expected)
	}
}

func TestPickingALabelInTheMenuAddsItWhenNotAppliedAndRemovesItWhenApplied(t *testing.T) {
	cases := map[string]struct {
		keys            []string
		expectedAdded   []string
		expectedRemoved []string
	}{
		"an unapplied label is added": {[]string{"d", "o", "c", "s"}, []string{"docs"}, nil},
		"an applied label is removed": {[]string{"b", "u", "g"}, nil, []string{"bug"}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			provider := newFakeProvider()
			provider.pullRequests[2].Labels = []string{"bug"}
			pr := provider.pullRequest(3)
			model := loadedBoardWith(t, provider)

			press(t, model, "down", "down", "L")
			press(t, model, test.keys...)
			press(t, model, "enter")

			assertCalls(t, provider, changeLabelsCall(pr, test.expectedAdded, test.expectedRemoved))
		})
	}
}

func TestLabelMenuKeepsTheRepositoryLabelsWhenListingThemAgainFails(t *testing.T) {
	provider := newFakeProvider()
	pr := provider.pullRequest(1)
	clock := &steppedClock{time: time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)}
	model := newSetup(provider).withClock(clock.now).started(t)

	provider.fail("RepositoryLabels", errorForTests)
	clock.advance(rememberedListLifetime)
	press(t, model, "r", "L")

	if options := menuOptions(model, "Label "+pr.Label()); !slices.Equal(options, provider.repositoryLabels) {
		t.Fatalf("options = %v, expected %v", options, provider.repositoryLabels)
	}
}

func TestLabelsThatFailedToListAreOfferedAfterTheNextRefresh(t *testing.T) {
	provider := newFakeProvider()
	pr := provider.pullRequest(1)
	provider.fail("RepositoryLabels", errorForTests)
	model := loadedBoardWith(t, provider)

	provider.fail("RepositoryLabels", nil)
	press(t, model, "r", "L")

	if options := menuOptions(model, "Label "+pr.Label()); !slices.Equal(options, provider.repositoryLabels) {
		t.Fatalf("options = %v, expected %v", options, provider.repositoryLabels)
	}
}
