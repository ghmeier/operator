package requests

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
	"github.com/ghmeier/operator/plugins/pullrequests"
	"github.com/ghmeier/operator/plugins/pullrequests/pullrequeststest"
)

func TestPullRequestsColumnListsThosePullRequestsWhoseBranchNamesTheRequest(t *testing.T) {
	source := pullrequests.Repository{Owner: "acme", Name: "storefront"}
	onBranch := func(number int, branch string) pullrequests.PullRequest {
		return pullrequests.PullRequest{Repository: source, Number: number, Title: branch, URL: fmt.Sprintf("https://example.test/pull/%d", number), HeadBranch: branch}
	}
	open := []pullrequests.PullRequest{
		onBranch(44, "sc-123-fourth"), onBranch(11, "sc-123-first"), onBranch(33, "alice/sc-123/third"),
		onBranch(22, "SC-123-second"), onBranch(55, "sc-1234-other"),
	}
	text := fmt.Sprintf("[pull_requests]\nprovider = %q\n", pullrequeststest.Register(t, &pullrequeststest.Provider{Source: source, Open: open}))
	registered := plugin.Registered()
	pullRequestsIndex := slices.IndexFunc(registered, func(candidate plugin.Plugin) bool { return candidate.Name() == pullrequests.BoardName })
	model := hostFor(t, text, map[string]*fakeProvider{"first": listing(retries)}, registered[pullRequestsIndex]).Model()
	plugintest.Resize(t, model, 200, 30)

	plugintest.Start(t, model)

	if shown := screen(model); !strings.Contains(shown, "#11 #22 #33 +1") {
		t.Fatalf("screen:\n%s", shown)
	}
}
