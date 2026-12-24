package agentsessions

import (
	"context"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

type listedRepositories struct {
	names     []string
	checkouts plugin.Checkouts

	mutex             sync.Mutex
	commonDirectories map[string]commonDirectory
}

type commonDirectory struct {
	path    string
	retryAt time.Time
}

const (
	commonDirectoryTimeLimit = 3 * time.Second
	commonDirectoryRetry     = 10 * time.Minute
)

func newListedRepositories(names []string, checkouts plugin.Checkouts) *listedRepositories {
	if len(checkouts) == 0 {
		return nil
	}
	return &listedRepositories{names: names, checkouts: checkouts, commonDirectories: map[string]commonDirectory{}}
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
	known, asked := listed.commonDirectories[directory]
	listed.mutex.Unlock()
	if asked && (known.path != "" || time.Now().Before(known.retryAt)) {
		return known.path, known.path != ""
	}
	answer := commonDirectory{path: readCommonDirectory(directory), retryAt: time.Now().Add(commonDirectoryRetry)}
	listed.mutex.Lock()
	defer listed.mutex.Unlock()
	listed.commonDirectories[directory] = answer
	return answer.path, answer.path != ""
}

func readCommonDirectory(directory string) string {
	ctx, cancel := context.WithTimeout(context.Background(), commonDirectoryTimeLimit)
	defer cancel()
	output, err := shell.RunInWithInputContext(ctx, directory, "", "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return ""
	}
	common, err := filepath.EvalSymlinks(strings.TrimSpace(string(output)))
	if err != nil {
		return ""
	}
	return common
}
