package pullrequests

import (
	"flag"
	"fmt"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

type changeSetOpener struct {
	pullRequests []PullRequest
}

func (*changeSetOpener) Name() string { return "change-set-opener" }

func (*changeSetOpener) Flags(*flag.FlagSet) {}

func (opener *changeSetOpener) Setup(host *plugin.Host) error {
	host.AddAction(BoardName, plugin.Action{Key: "z", Run: func(selection plugin.Selection) plugin.Effect {
		open, _ := host.OpenerFor(ChangeSetKind)
		return selection.Open(open(selection, ChangeSet{Title: "A plan", PullRequests: opener.pullRequests}))
	}})
	return nil
}

func addedLineDiff(path string, lines ...string) string {
	var text strings.Builder
	text.WriteString(fmt.Sprintf("diff --git a/%[1]s b/%[1]s\n--- a/%[1]s\n+++ b/%[1]s\n@@ -0,0 +1,%d @@\n", path, len(lines)))
	for _, line := range lines {
		text.WriteString("+" + line + "\n")
	}
	return text.String()
}

type changeSetFixture struct {
	model    *plugin.Model
	first    PullRequest
	second   PullRequest
	provider *fakeProvider
}

func openedChangeSet(t *testing.T, firstDiff, secondDiff string) changeSetFixture {
	t.Helper()
	provider := newFakeProvider()
	first, second := provider.pullRequest(1), provider.pullRequest(3)
	provider.diffs = map[string]string{first.URL: firstDiff, second.URL: secondDiff}
	model := newSetup(provider).alongside(&changeSetOpener{pullRequests: []PullRequest{first, second}}).started(t)
	plugintest.Resize(t, model, 200, 30)
	press(t, model, "z")
	return changeSetFixture{model: model, first: first, second: second, provider: provider}
}

func (fixture changeSetFixture) arrives(t *testing.T, pr PullRequest, diff string) {
	t.Helper()
	plugintest.Send(t, fixture.model, diffLoadedMessage{pullRequest: pr, load: 1000, diff: loadedDiff{files: parseDiff(diff)}})
}

const endOfLine = "!"

func TestLongLineIsWrappedAgainWhenALaterPullRequestWidensTheFileList(t *testing.T) {
	var words []string
	for number := range 30 {
		words = append(words, fmt.Sprintf("word%02d", number))
	}
	fixture := openedChangeSet(t, addedLineDiff("short.py", strings.Join(words, " ")+endOfLine), "")

	fixture.arrives(t, fixture.second, addedLineDiff("a/rather/deeply/nested/directory/with/a/long/path/to_the_file.py", "x"))

	if shown := view(fixture.model); !strings.Contains(shown, endOfLine) {
		t.Fatalf("the end of the long line is cut off:\n%s", shown)
	}
}

func TestViewStaysOnTheFileBeingReadWhenAnEarlierPullRequestLoadsAfterTheKeyPress(t *testing.T) {
	fixture := openedChangeSet(t, "", addedLineDiff("read.py", "one", "two", "three"))
	press(t, fixture.model, "down")

	fixture.arrives(t, fixture.first, addedLineDiff("early.py", "late"))

	if shown := view(fixture.model); !strings.Contains(shown, "pull request 2 of 2") {
		t.Fatalf("the view moved away from the second pull request:\n%s", shown)
	}
}
