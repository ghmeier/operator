package agentplans

import (
	"github.com/ghmeier/operator/internal/registry"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

type Provider interface {
	Logins(directory, repository string, commitByEmail map[string]string) (map[string]string, error)
	PullRequests(directory, repository string, links []Link) (map[Link][]pullrequests.PullRequest, error)
}

type ProviderFactory func() (Provider, error)

var providers = registry.New[ProviderFactory](pluginName, "provider", "agent plans provider")

func RegisterProvider(name string, factory ProviderFactory) {
	providers.Register(name, factory)
}

func newProvider(name string) (Provider, error) {
	factory, err := providers.Lookup(name)
	if err != nil {
		return nil, err
	}
	return factory()
}
