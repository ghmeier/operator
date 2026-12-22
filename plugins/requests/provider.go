package requests

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/registry"
)

// Provider answers each configured source in the order of the file, with one listing each.
type Provider interface {
	Listings() []Listing
}

type Listing struct {
	Requests []Request
	Err      error
}

type SectionDecoder func(name string, target any) error

type ProviderFactory func(decodeSection SectionDecoder) (Provider, error)

var providers = registry.New[ProviderFactory](pluginName, "providers", "request provider")

func RegisterProvider(name string, factory ProviderFactory) {
	providers.Register(name, factory)
}

type Source struct {
	Repository string `toml:"repository"`
	Search     string `toml:"search"`
}

var repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func CheckSources(table string, sources []Source) error {
	if len(sources) == 0 {
		return fmt.Errorf(`[%s] sources is required; add at least one [[%s.sources]] with a repository`, table, table)
	}
	for index, source := range sources {
		if !repositoryPattern.MatchString(source.Repository) {
			return fmt.Errorf(`[%s] sources entry %d: repository must be written as "owner/name", not %q`, table, index+1, source.Repository)
		}
		if first := slices.Index(sources, source); first != index {
			return fmt.Errorf("[%s] sources entry %d has the same repository and search as entry %d", table, index+1, first+1)
		}
	}
	return nil
}

func shortRepository(repository string) string {
	_, name, found := strings.Cut(repository, "/")
	if !found {
		return repository
	}
	return name
}
