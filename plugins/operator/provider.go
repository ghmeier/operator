package operator

import (
	"context"

	"github.com/ghmeier/operator/internal/registry"
)

type Provider interface {
	Wake(ctx context.Context, prompt string) (Reply, error)
}

type Reply struct {
	Text     string
	ToolUses []ToolUse
}

type ToolUse struct {
	Name   string
	Input  string
	Failed bool
}

type ProviderSettings struct {
	Model         string
	Effort        string
	Instructions  func() (string, error)
	ToolServerURL string
}

type ProviderFactory func(settings ProviderSettings) (Provider, error)

var providers = registry.New[ProviderFactory](pluginName, "operator provider")

func RegisterProvider(name string, factory ProviderFactory) {
	providers.Register(name, factory)
}

func newProvider(name string, settings ProviderSettings) (Provider, error) {
	factory, err := providers.Lookup(name)
	if err != nil {
		return nil, err
	}
	return factory(settings)
}
