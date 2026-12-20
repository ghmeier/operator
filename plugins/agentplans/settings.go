package agentplans

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/images"
	"github.com/ghmeier/operator/internal/plugin"
)

const (
	defaultProviderName  = "github"
	defaultDocumentsName = "apl"
)

type checkout struct {
	name      string
	path      string
	documents Documents
	types     *typesCache
	recent    *recentDocs
}

type settings struct {
	checkouts    []checkout
	editor       config.Editor
	providerName string
	documents    Documents
	logins       *loginResolver
	pullRequests *pullRequestLookup
	images       *images.Gallery
	display      plugin.Display
}

func loadSettings(decodeSection func(name string, target any) error, resolvePath func(path string) (string, error)) (settings, error) {
	var section struct {
		plugin.Display
		Repositories []string `toml:"repositories"`
		Documents    string   `toml:"documents"`
		Command      []string `toml:"command"`
		Provider     string   `toml:"provider"`
	}
	if err := decodeSection(pluginName, &section); err != nil {
		return settings{}, err
	}
	if len(section.Repositories) == 0 {
		return settings{}, fmt.Errorf("[%s] repositories must list at least one local checkout", pluginName)
	}
	command, err := config.ResolveCommand(section.Command, resolvePath)
	if err != nil {
		return settings{}, fmt.Errorf("[%s] command: %w", pluginName, err)
	}
	documents, err := newDocuments(cmp.Or(section.Documents, defaultDocumentsName), DocumentsSettings{Command: command})
	if err != nil {
		return settings{}, err
	}
	loaded := settings{providerName: cmp.Or(section.Provider, defaultProviderName), documents: documents, display: section.Display}
	for _, configured := range section.Repositories {
		path, err := resolvePath(configured)
		if err != nil {
			return settings{}, fmt.Errorf("[%s] repositories: cannot resolve %q: %w", pluginName, configured, err)
		}
		if err := verifyCheckout(path, configured, documents.Directory()); err != nil {
			return settings{}, err
		}
		name := filepath.Base(path)
		for _, earlier := range loaded.checkouts {
			if earlier.name == name {
				return settings{}, fmt.Errorf("[%s] repositories: %q and %q are both named %q, and the name is how a repository is told apart", pluginName, earlier.path, path, name)
			}
		}
		loaded.checkouts = append(loaded.checkouts, checkout{name: name, path: path, documents: documents, types: &typesCache{}, recent: &recentDocs{}})
	}
	return loaded, nil
}

func (settings settings) checkoutNamed(name string) (checkout, bool) {
	for _, candidate := range settings.checkouts {
		if candidate.name == name {
			return candidate, true
		}
	}
	return checkout{}, false
}

func verifyCheckout(path, configured, directory string) error {
	_, err := os.Stat(filepath.Join(path, directory))
	switch {
	case err == nil:
		return nil
	case directory == "":
		return fmt.Errorf("[%s] repositories: cannot read %q (%v)", pluginName, configured, err)
	default:
		return fmt.Errorf("[%s] repositories: %q has no %s directory (%v)", pluginName, configured, directory, err)
	}
}
