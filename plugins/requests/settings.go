package requests

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
)

const defaultProviderName = "github_issues"

type settings struct {
	providerNames []string
	cloneRoot     string
	display       plugin.Display
}

func loadSettings(decodeSection SectionDecoder, resolvePath func(path string) (string, error), sharedCloneRoot string) (settings, error) {
	var section struct {
		plugin.Display
		Providers *[]string `toml:"providers"`
		CloneRoot string    `toml:"clone_root"`
	}
	if err := decodeSection(pluginName, &section); err != nil {
		return settings{}, err
	}
	names := []string{defaultProviderName}
	if section.Providers != nil {
		names = *section.Providers
	}
	if len(names) == 0 {
		return settings{}, fmt.Errorf("[%s] providers must name at least one provider", pluginName)
	}
	for index, name := range names {
		if strings.TrimSpace(name) == "" {
			return settings{}, fmt.Errorf("[%s] providers must not contain an empty name", pluginName)
		}
		if slices.Contains(names[:index], name) {
			return settings{}, fmt.Errorf("[%s] providers names %q more than once", pluginName, name)
		}
	}
	cloneRootSetting := "clone_root"
	if section.CloneRoot != "" {
		cloneRootSetting = "[" + pluginName + "] clone_root"
	}
	cloneRoot, err := resolvePath(cmp.Or(section.CloneRoot, sharedCloneRoot))
	if err != nil {
		return settings{}, fmt.Errorf("%s: %w", cloneRootSetting, err)
	}
	return settings{providerNames: names, cloneRoot: cloneRoot, display: section.Display}, nil
}
