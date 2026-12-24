package agentplans

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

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
	sharedPaths  []string
	editor       config.Editor
	providerName string
	documents    Documents
	logins       *loginResolver
	pullRequests *pullRequestLookup
	images       *images.Gallery
	display      plugin.Display
}

func loadSettings(decodeSection func(name string, target any) error, resolvePath func(path string) (string, error), sharedRepositories []string, cloneRoot string) (settings, error) {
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
		return settings{}, fmt.Errorf(`[%s] has no repositories to show; set repositories at the top of the file, each one as "owner/name", or [%s] repositories, each one a local checkout`, pluginName, pluginName)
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
		if loaded.sharedPaths, err = clonePaths(resolvePath, cloneRoot, sharedRepositories); err != nil {
			return settings{}, err
		}
		for _, path := range loaded.sharedPaths {
			if isDirectory(filepath.Join(path, documents.Directory())) {
				loaded.addCheckout(path)
			}
		}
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
	settings.checkouts = append(settings.checkouts, checkout{name: filepath.Base(path), path: path, documents: settings.documents, types: &typesCache{}, recent: &recentDocs{}})
}

func clonePaths(resolvePath func(path string) (string, error), cloneRoot string, repositories []string) ([]string, error) {
	root, err := resolvePath(cloneRoot)
	if err != nil {
		return nil, fmt.Errorf("clone_root: %w", err)
	}
	var paths []string
	for _, repository := range repositories {
		_, name, _ := strings.Cut(repository, "/")
		if path := filepath.Join(root, name); !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func (settings settings) sharedCheckoutsCheck() plugin.Check {
	return plugin.Check{Title: "repositories", Run: func() []plugin.Finding {
		directory := settings.documents.Directory()
		var used, missing, uninitialized []string
		for _, path := range settings.sharedPaths {
			switch {
			case isDirectory(filepath.Join(path, directory)):
				used = append(used, path)
			case isDirectory(path):
				uninitialized = append(uninitialized, path)
			default:
				missing = append(missing, path)
			}
		}
		var findings []plugin.Finding
		if len(used) > 0 {
			findings = append(findings, plugin.Finding{
				Severity: plugin.Passed,
				Text:     fmt.Sprintf("repositories: %s lists the documents of %s.", pluginName, strings.Join(used, ", ")),
			})
		}
		if len(missing) > 0 {
			findings = append(findings, plugin.Finding{
				Severity: plugin.Warning,
				Text:     fmt.Sprintf("repositories: no checkout at %s, so %s lists nothing from there.", strings.Join(missing, ", "), pluginName),
				Fix:      "Clone there, or set clone_root to the directory your clones are in.",
			})
		}
		if len(uninitialized) > 0 {
			findings = append(findings, plugin.Finding{
				Severity: plugin.Warning,
				Text:     fmt.Sprintf("repositories: no %s in %s, so %s lists nothing from there.", directory, strings.Join(uninitialized, ", "), pluginName),
				Fix:      fmt.Sprintf("Run `%s` there.", settings.documents.InitCommand()),
			})
		}
		return findings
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
