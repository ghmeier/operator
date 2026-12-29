package github

import (
	"path"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/recent"
	"github.com/ghmeier/operator/plugins/workflows"
)

func init() {
	workflows.RegisterProvider("github", func(repositories []workflows.Repository) (workflows.Provider, error) {
		return newProvider(repositories), nil
	})
}

type provider struct {
	repositories          []workflows.Repository
	mutex                 sync.Mutex
	workflowsByRepository map[workflows.Repository]*recent.Listing[workflows.Workflow]
	runListings           map[workflows.Repository]*recent.Listing[workflows.Run]
	keptListings          map[string]keptListing
	now                   func() time.Time
}

const workflowsLifetime = 15 * time.Minute

func newProvider(repositories []workflows.Repository) *provider {
	return &provider{
		repositories:          repositories,
		workflowsByRepository: map[workflows.Repository]*recent.Listing[workflows.Workflow]{},
		runListings:           map[workflows.Repository]*recent.Listing[workflows.Run]{},
		keptListings:          map[string]keptListing{},
		now:                   time.Now,
	}
}

func listingOf[Item any](github *provider, listings map[workflows.Repository]*recent.Listing[Item], repository workflows.Repository, lifetime time.Duration) *recent.Listing[Item] {
	github.mutex.Lock()
	defer github.mutex.Unlock()
	listing, known := listings[repository]
	if !known {
		listing = recent.NewListing[Item](lifetime, github.now)
		listings[repository] = listing
	}
	return listing
}

// A run of a pull request names the version of the file it ran with after an @.
func baseName(workflowPath string) string {
	file, _, _ := strings.Cut(workflowPath, "@")
	return path.Base(file)
}
