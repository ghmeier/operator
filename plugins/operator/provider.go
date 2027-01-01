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
	Text           string
	ToolUses       []ToolUse
	Provider       string
	Model          string
	ConversationID string
	Usage          Usage
}

type ToolUse struct {
	Name   string `json:"name"`
	Input  string `json:"input"`
	Failed bool   `json:"failed"`
}

type Usage struct {
	InputTokens      int `json:"input_tokens"`
	CacheReadTokens  int `json:"cache_read_tokens"`
	CacheWriteTokens int `json:"cache_write_tokens"`
	OutputTokens     int `json:"output_tokens"`
	ModelCalls       int `json:"model_calls"`
}

func (usage Usage) plus(other Usage) Usage {
	return Usage{
		InputTokens:      usage.InputTokens + other.InputTokens,
		CacheReadTokens:  usage.CacheReadTokens + other.CacheReadTokens,
		CacheWriteTokens: usage.CacheWriteTokens + other.CacheWriteTokens,
		OutputTokens:     usage.OutputTokens + other.OutputTokens,
		ModelCalls:       usage.ModelCalls + other.ModelCalls,
	}
}

type ProviderSettings struct {
	Command       []string
	Model         string
	Effort        string
	Instructions  func() (string, error)
	ToolServerURL string
	StatePath     string
	StartFresh    bool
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
