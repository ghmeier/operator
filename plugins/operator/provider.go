package operator

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/ghmeier/operator/internal/registry"
)

const providerStateKind = "operator-provider"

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
	StatePath     string
}

type ProviderFactory func(settings ProviderSettings) (Provider, error)

var providers = registry.New[ProviderFactory](pluginName, "provider", "operator provider")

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

func CompactInput(input json.RawMessage) string {
	var compact bytes.Buffer
	if err := json.Compact(&compact, input); err != nil {
		return ""
	}
	if text := compact.String(); text != "{}" && text != "null" {
		return text
	}
	return ""
}
