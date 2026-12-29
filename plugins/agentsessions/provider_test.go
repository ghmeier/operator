package agentsessions

import (
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/pullrequests/pullrequeststest"
)

func TestPluginRejectsAnUnknownProviderNamingTheKey(t *testing.T) {
	pullRequestProvider := &pullrequeststest.Provider{Source: newBoardFixture().source}
	text := "plugins = [\"pull_requests\", \"agent_sessions\"]\n[pull_requests]\nprovider = \"" + pullrequeststest.Register(t, pullRequestProvider) +
		"\"\n[agent_sessions]\nprovider = \"other\"\n"

	_, err := plugin.NewHost("config.toml", configtest.Load(t, text), plugin.Registered())

	if err == nil || !strings.Contains(err.Error(), "[agent_sessions] provider") {
		t.Fatalf("error = %v", err)
	}
}

func TestPluginStartsWithoutAddingToTheBoardWhenPullRequestsAreNotEnabled(t *testing.T) {
	registerFake(t, &fakeProvider{})
	text := "plugins = [\"agent_sessions\"]\n[agent_sessions]\nprovider = \"fake\"\n"

	_, err := plugin.NewHost("config.toml", configtest.Load(t, text), plugin.Registered())

	if err != nil {
		t.Fatal(err)
	}
}
