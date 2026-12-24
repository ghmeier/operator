package pullrequests

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
)

const defaultProviderName = "github"

type boardSettings struct {
	ProviderName     string
	CloneRoot        string
	CloneRootSetting string
	Order            []tier
	AgentTiers       []tier
	Display          plugin.Display
}

var defaultAgentTiers = []tier{tierMyDrafts, tierMyAwaitingReview, tierMyReviewed}

func DefaultAgentTierNames() []string {
	names := make([]string, len(defaultAgentTiers))
	for index, name := range defaultAgentTiers {
		names[index] = string(name)
	}
	return names
}

func loadSettings(decodeSection SectionDecoder, resolvePath func(path string) (string, error), sharedCloneRoot string) (boardSettings, error) {
	var section struct {
		plugin.Display
		Provider     string    `toml:"provider"`
		CloneRoot    string    `toml:"clone_root"`
		Order        []string  `toml:"order"`
		AgentTiers   *[]string `toml:"agent_tiers"`
		Repositories any       `toml:"repositories"`
		ReviewTeam   any       `toml:"review_team"`
	}
	if err := decodeSection(pluginName, &section); err != nil {
		return boardSettings{}, err
	}
	providerName := cmp.Or(section.Provider, defaultProviderName)
	if section.Repositories != nil {
		return boardSettings{}, movedKeyError("repositories", providerName)
	}
	if section.ReviewTeam != nil {
		return boardSettings{}, movedKeyError("review_team", providerName)
	}
	cloneRootSetting := "clone_root"
	if section.CloneRoot != "" {
		cloneRootSetting = "[" + pluginName + "] clone_root"
	}
	cloneRoot, err := resolvePath(cmp.Or(section.CloneRoot, sharedCloneRoot))
	if err != nil {
		return boardSettings{}, fmt.Errorf("%s: %w", cloneRootSetting, err)
	}
	order, err := parseTiers("order", section.Order)
	if err != nil {
		return boardSettings{}, err
	}
	agentTiers := slices.Clone(defaultAgentTiers)
	if section.AgentTiers != nil {
		if agentTiers, err = parseTiers("agent_tiers", *section.AgentTiers); err != nil {
			return boardSettings{}, err
		}
	}
	return boardSettings{ProviderName: providerName, CloneRoot: cloneRoot, CloneRootSetting: cloneRootSetting, Order: order, AgentTiers: agentTiers, Display: section.Display}, nil
}

func CheckTierNames(table, key string, names []string) error {
	for position, name := range names {
		if !slices.Contains(allTiers, tier(name)) {
			return fmt.Errorf("[%s] %s: %q is not a tier; the tiers are %s", table, key, name, strings.Join(TierNames(), ", "))
		}
		if slices.Contains(names[:position], name) {
			return fmt.Errorf("[%s] %s: %q is listed more than once; the tiers are %s", table, key, name, strings.Join(TierNames(), ", "))
		}
	}
	return nil
}

func parseTiers(key string, names []string) ([]tier, error) {
	if err := CheckTierNames(pluginName, key, names); err != nil {
		return nil, err
	}
	var tiers []tier
	for _, name := range names {
		tiers = append(tiers, tier(name))
	}
	return tiers, nil
}

func movedKeyError(key, providerName string) error {
	if key == "repositories" {
		return fmt.Errorf("[%s] %s now belongs at the top of the file, or under [%s], the table named after the provider", pluginName, key, providerName)
	}
	return fmt.Errorf("[%s] %s now belongs under [%s], the table named after the provider", pluginName, key, providerName)
}
