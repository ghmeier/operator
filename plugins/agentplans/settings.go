package agentplans

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/images"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/recent"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

const (
	defaultProviderName  = "github"
	defaultDocumentsName = "apl"
)

type checkout struct {
	name       string
	repository string
	path       string
	documents  Documents
	types      *typesCache
	recent     *recent.Listing[Doc]
}

func newCheckout(path string, documents Documents) checkout {
	return checkout{
		name: filepath.Base(path), path: path, documents: documents, types: &typesCache{},
		recent: recent.NewListing[Doc](recentDocsLifetime, func() time.Time { return currentTime() }),
	}
}

type settings struct {
	checkouts    []checkout
	sharedPaths  []string
	editor       config.Editor
	providerName string
	documents    Documents
	logins       *loginResolver
	pullRequests *pullRequestLookup
	images       *images.Gallery
	display      plugin.Display
}

func loadSettings(decodeSection func(name string, target any) error, resolvePath func(path string) (string, error), sharedRepositories []string, sharedCheckouts plugin.Checkouts) (settings, error) {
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
	switch {
	case section.Repositories != nil && len(section.Repositories) == 0:
		return settings{}, fmt.Errorf("[%s] repositories must list at least one local checkout, or be left out to use the top-level repositories", pluginName)
	case section.Repositories == nil && len(sharedRepositories) == 0:
		return settings{}, plugin.NoRepositories(fmt.Errorf(`[%s] has no repositories to show; set repositories at the top of the file to the directories of your clones, or [%s] repositories, each one a local checkout`, pluginName, pluginName))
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
	if section.Repositories == nil {
		loaded.addSharedCheckouts(sharedRepositories, sharedCheckouts)
		return loaded, nil
	}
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
		loaded.addCheckout(path)
	}
	return loaded, nil
}

func (settings *settings) addCheckout(path string) {
	settings.checkouts = append(settings.checkouts, newCheckout(path, settings.documents))
}

func (settings *settings) addSharedCheckouts(repositories []string, checkouts plugin.Checkouts) {
	var documented []string
	for _, repository := range repositories {
		path := checkouts.Listed(repository)
		if path == "" {
			continue
		}
		settings.sharedPaths = append(settings.sharedPaths, path)
		if isDirectory(filepath.Join(path, settings.documents.Directory())) {
			documented = append(documented, repository)
		}
	}
	for _, repository := range documented {
		name := repositoryName(repository)
		sharesItsName := slices.ContainsFunc(documented, func(other string) bool {
			return other != repository && strings.EqualFold(repositoryName(other), name)
		})
		if sharesItsName {
			name = repository
		}
		settings.addCheckout(checkouts.Listed(repository))
		added := &settings.checkouts[len(settings.checkouts)-1]
		added.name, added.repository = name, repository
	}
}

func repositoryName(repository string) string {
	_, name, _ := strings.Cut(repository, "/")
	return name
}

func (settings settings) repositoryAt(directory string) string {
	for _, checkout := range settings.checkouts {
		if checkout.path == directory {
			return checkout.repository
		}
	}
	return ""
}

func (checkout checkout) fullestName() string {
	return cmp.Or(checkout.repository, checkout.name)
}

func (checkout checkout) holds(repository pullrequests.Repository) bool {
	if checkout.repository != "" {
		return strings.EqualFold(checkout.repository, repository.FullName())
	}
	return checkout.name == repository.Name
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func (settings settings) sharedCheckoutsCheck() plugin.Check {
	return plugin.Check{Title: "documents of repositories", Run: func() []plugin.Finding {
		directory := settings.documents.Directory()
		var uninitialized []string
		for _, path := range settings.sharedPaths {
			if !isDirectory(filepath.Join(path, directory)) {
				uninitialized = append(uninitialized, path)
			}
		}
		if len(uninitialized) == 0 {
			return nil
		}
		return []plugin.Finding{{
			Severity: plugin.Suggestion,
			Text:     fmt.Sprintf("repositories: no %s in %s, so %s lists nothing from there.", directory, strings.Join(uninitialized, ", "), pluginName),
			Fix:      fmt.Sprintf("Ask an agent for a plan, or run `%s` there.", settings.documents.FirstDocumentCommand()),
		}}
	}}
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
