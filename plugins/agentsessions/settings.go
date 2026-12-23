package agentsessions

import (
	"fmt"
	"slices"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/plugin"
)

const (
	defaultProviderName = "claude"
	defaultRelayModel   = "haiku"
	defaultMark         = "🤖"
)

type configuredProviders struct {
	key   string
	names []string
}

type settings struct {
	chat          bool
	command       []string
	display       plugin.Display
	mark          string
	providers     configuredProviders
	relayModel    string
	windowCommand []string
}

func loadSettings(decodeSection func(name string, target any) error, resolvePath func(path string) (string, error)) (settings, error) {
	var section struct {
		plugin.Display
		Chat          bool      `toml:"chat"`
		Command       []string  `toml:"command"`
		Mark          *string   `toml:"mark"`
		Provider      *string   `toml:"provider"`
		Providers     *[]string `toml:"providers"`
		RelayModel    *string   `toml:"relay_model"`
		WindowCommand *[]string `toml:"window_command"`
	}
	if err := decodeSection(pluginName, &section); err != nil {
		return settings{}, err
	}
	loaded := settings{chat: section.Chat, display: section.Display, relayModel: defaultRelayModel, mark: defaultMark}
	if section.Mark != nil {
		loaded.mark = *section.Mark
	}
	switch {
	case section.Provider != nil && section.Providers != nil:
		return settings{}, fmt.Errorf("[%s] sets both provider and providers; use providers, which takes a list", pluginName)
	case section.Provider != nil:
		loaded.providers = configuredProviders{key: "provider", names: []string{*section.Provider}}
	case section.Providers != nil:
		loaded.providers = configuredProviders{key: "providers", names: *section.Providers}
	}
	if err := validateProviderNames(loaded.providers); err != nil {
		return settings{}, err
	}
	if section.RelayModel != nil {
		loaded.relayModel = *section.RelayModel
	}
	if loaded.relayModel == "" {
		return settings{}, fmt.Errorf("[%s] relay_model must name a model, such as %q", pluginName, defaultRelayModel)
	}
	if section.WindowCommand != nil {
		windowCommand := *section.WindowCommand
		if len(windowCommand) == 0 || windowCommand[0] == "" {
			return settings{}, fmt.Errorf("[%s] window_command must start with the program that opens the window; leave it out to turn start_session off", pluginName)
		}
		loaded.windowCommand = windowCommand
	}
	if section.Command != nil && (len(section.Command) == 0 || section.Command[0] == "") {
		return settings{}, fmt.Errorf("[%s] command must start with the program that lists sessions; leave it out to use no external provider", pluginName)
	}
	command, err := config.ResolveCommand(section.Command, resolvePath)
	if err != nil {
		return settings{}, fmt.Errorf("[%s] command: %w", pluginName, err)
	}
	loaded.command = command
	return loaded, nil
}

func validateProviderNames(configured configuredProviders) error {
	if configured.key == "" {
		return nil
	}
	if len(configured.names) == 0 {
		return fmt.Errorf("[%s] providers is empty; list at least one provider, or leave providers out", pluginName)
	}
	for index, name := range configured.names {
		if name == "" {
			return fmt.Errorf("[%s] %s has an empty provider name; name a provider such as %q", pluginName, configured.key, defaultProviderName)
		}
		if slices.Contains(configured.names[:index], name) {
			return fmt.Errorf("[%s] %s lists %q more than once; list each provider once", pluginName, configured.key, name)
		}
	}
	return nil
}
