package requests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/config/configtest"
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
	fake := listing(retries)
	RegisterProvider("first", func(SectionDecoder) (Provider, error) { return fake, nil })
	t.Cleanup(func() { providers.Unregister("first") })
	text := fmt.Sprintf("plugins = [%q, %q]\n[pull_requests]\nprovider = %q\n[requests]\nproviders = [\"first\"]\n",
		pluginName, pullrequests.BoardName, pullrequeststest.Register(t, &pullrequeststest.Provider{Source: source, Open: open}))
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), plugin.Registered())
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	plugintest.Resize(t, model, 200, 30)

	plugintest.Start(t, model)

	if shown := screen(model); !strings.Contains(shown, "#11 #22 #33 +1") {
		t.Fatalf("screen:\n%s", shown)
	}
}
