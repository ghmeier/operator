package operator

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/plugins/pullrequests"
	"github.com/ghmeier/operator/plugins/requests"
)

const (
	defaultProviderName    = "claude"
	defaultMaxTurnsPerHour = 30
)

type ignoredEvent struct {
	board string
	kind  string
}

func (ignored ignoredEvent) matches(event plugin.Event) bool {
	return (ignored.board == "" || ignored.board == event.Board) && (ignored.kind == "" || ignored.kind == event.Kind)
}

var defaultIgnoredEvents = []ignoredEvent{
	{board: pullrequests.BoardName, kind: pullrequests.EventOpened},
	{board: pullrequests.BoardName, kind: pullrequests.EventLeft},
	{board: pullrequests.BoardName, kind: pullrequests.EventClosed},
	{board: requests.BoardName, kind: requests.EventOpened},
	{board: requests.BoardName, kind: requests.EventClosed},
	{board: requests.BoardName, kind: requests.EventStatusChanged},
}

var efforts = []string{"low", "medium", "high", "xhigh", "max"}

var defaultTiers = pullrequests.DefaultAgentTierNames()

type providerNames struct {
	names   []string
	present bool
}

func (value *providerNames) UnmarshalTOML(data any) error {
	value.present = true
	switch typed := data.(type) {
	case string:
		value.names = []string{typed}
	case []any:
		value.names = make([]string, 0, len(typed))
		for _, entry := range typed {
			name, isString := entry.(string)
			if !isString {
				return fmt.Errorf("[%s] provider must be a name or a list of names", pluginName)
			}
			value.names = append(value.names, name)
		}
	default:
		return fmt.Errorf("[%s] provider must be a name or a list of names", pluginName)
	}
	return nil
}

func checkProviderNames(names []string) error {
	if len(names) == 0 {
		return fmt.Errorf("[%s] provider must name at least one provider", pluginName)
	}
	for index, name := range names {
		if name == "" {
			return fmt.Errorf("[%s] provider must not contain an empty name", pluginName)
		}
		if slices.Contains(names[:index], name) {
			return fmt.Errorf("[%s] provider names %q more than once", pluginName, name)
		}
	}
	return nil
}

type settings struct {
	command          []string
	providerNames    []string
	model            string
	effort           string
	maxTurnsPerHour  int
	tiers            []string
	ignoredEvents    []ignoredEvent
	instructionsFile string
	instructions     string
	display          plugin.Display
}

func loadSettings(decodeSection func(name string, target any) error, resolvePath func(path string) (string, error)) (settings, error) {
	var section struct {
		Command []string `toml:"command"`
		plugin.Display
		Provider        providerNames `toml:"provider"`
		Model           *string       `toml:"model"`
		Effort          string        `toml:"effort"`
		MaxTurnsPerHour *int          `toml:"max_turns_per_hour"`
		Tiers           *[]string     `toml:"tiers"`
		IgnoredEvents   *[]struct {
			Board string `toml:"board"`
			Kind  string `toml:"kind"`
		} `toml:"ignored_events"`
		InstructionsFile string `toml:"instructions_file"`
		Instructions     string `toml:"instructions"`
	}
	if err := decodeSection(pluginName, &section); err != nil {
		return settings{}, err
	}
	command, err := config.ResolveCommand(section.Command, resolvePath)
	if err != nil {
		return settings{}, fmt.Errorf("[operator] command: %w", err)
	}
	loaded := settings{
		command:         command,
		providerNames:   section.Provider.names,
		effort:          section.Effort,
		maxTurnsPerHour: defaultMaxTurnsPerHour,
		tiers:           slices.Clone(defaultTiers),
		ignoredEvents:   slices.Clone(defaultIgnoredEvents),
		instructions:    section.Instructions,
		display:         section.Display,
	}
	if section.Provider.present {
		if err := checkProviderNames(section.Provider.names); err != nil {
			return settings{}, err
		}
	} else {
		loaded.providerNames = []string{defaultProviderName}
	}
	if section.Command != nil && !slices.Contains(loaded.providerNames, "external") {
		return settings{}, fmt.Errorf("[operator] command requires the external provider")
	}
	if section.Model != nil {
		loaded.model = *section.Model
		if loaded.model == "" {
			return settings{}, fmt.Errorf("[%s] model must name a model when it is set; leave it out to use the provider's default", pluginName)
		}
	}
	if loaded.effort != "" && !slices.Contains(efforts, loaded.effort) {
		return settings{}, fmt.Errorf("[%s] effort must be one of %s, not %q", pluginName, strings.Join(efforts, ", "), loaded.effort)
	}
	if section.MaxTurnsPerHour != nil {
		loaded.maxTurnsPerHour = *section.MaxTurnsPerHour
	}
	if loaded.maxTurnsPerHour < 1 {
		return settings{}, fmt.Errorf("[%s] max_turns_per_hour must be at least 1, not %d", pluginName, loaded.maxTurnsPerHour)
	}
	if section.Tiers != nil {
		loaded.tiers = *section.Tiers
	}
	if err := pullrequests.CheckTierNames(pluginName, "tiers", loaded.tiers); err != nil {
		return settings{}, err
	}
	if section.IgnoredEvents != nil {
		loaded.ignoredEvents = []ignoredEvent{}
		for index, entry := range *section.IgnoredEvents {
			if entry.Board == "" && entry.Kind == "" {
				return settings{}, fmt.Errorf("[%s] ignored_events entry %d needs a board, a kind, or both", pluginName, index+1)
			}
			loaded.ignoredEvents = append(loaded.ignoredEvents, ignoredEvent{board: entry.Board, kind: entry.Kind})
		}
	}
	if section.InstructionsFile != "" {
		path, err := instructionsPath(section.InstructionsFile, resolvePath)
		if err != nil {
			return settings{}, err
		}
		loaded.instructionsFile = path
	}
	return loaded, nil
}

func instructionsPath(path string, resolvePath func(path string) (string, error)) (string, error) {
	expanded, err := resolvePath(path)
	if err != nil {
		return "", fmt.Errorf("[%s] instructions_file: %w", pluginName, err)
	}
	info, err := os.Stat(expanded)
	if err != nil {
		return "", fmt.Errorf("[%s] instructions_file cannot be read: %w", pluginName, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("[%s] instructions_file %s is a directory, not a file", pluginName, expanded)
	}
	return expanded, nil
}
