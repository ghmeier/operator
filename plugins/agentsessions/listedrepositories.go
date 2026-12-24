package agentsessions

import (
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

type listedRepositories struct {
	names     []string
	checkouts plugin.Checkouts

	mutex             sync.Mutex
	commonDirectories map[string]string
}

func newListedRepositories(names []string, checkouts plugin.Checkouts) *listedRepositories {
	if len(checkouts) == 0 {
		return nil
	}
	return &listedRepositories{names: names, checkouts: checkouts, commonDirectories: map[string]string{}}
}

func (listed *listedRepositories) repositoryAt(directory string) (string, bool) {
	if listed == nil || directory == "" {
		return "", false
	}
	common, found := listed.commonDirectory(directory)
	if !found {
		return "", false
	}
	for _, name := range listed.names {
		checkout := listed.checkouts.Listed(name)
		if checkout == "" {
			continue
		}
		if listedCommon, found := listed.commonDirectory(checkout); found && listedCommon == common {
			return listed.shortName(name), true
		}
	}
	return "", false
}

func (listed *listedRepositories) shortName(repository string) string {
	short := path.Base(repository)
	if slices.ContainsFunc(listed.names, func(other string) bool { return other != repository && strings.EqualFold(path.Base(other), short) }) {
		return repository
	}
	return short
}

func (listed *listedRepositories) commonDirectory(directory string) (string, bool) {
	listed.mutex.Lock()
	defer listed.mutex.Unlock()
	if common, known := listed.commonDirectories[directory]; known {
		return common, true
	}
	output, err := shell.RunIn(directory, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", false
	}
	common, err := filepath.EvalSymlinks(strings.TrimSpace(string(output)))
	if err != nil {
		return "", false
	}
	listed.commonDirectories[directory] = common
	return common, true
}
