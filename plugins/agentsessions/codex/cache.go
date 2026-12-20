package codex

import (
	"os"
	"sync"
	"time"
)

type cache struct {
	mutex         sync.Mutex
	rolloutByPath map[string]cachedRollout
	names         cachedNames
}

type cachedRollout struct {
	size         int64
	modifiedTime time.Time
	rollout      rollout
}

type cachedNames struct {
	path         string
	size         int64
	modifiedTime time.Time
	names        map[string]string
}

func newCache() *cache {
	return &cache{rolloutByPath: map[string]cachedRollout{}}
}

func (cache *cache) rollout(path string, info os.FileInfo) (rollout, error) {
	cache.mutex.Lock()
	cached, found := cache.rolloutByPath[path]
	cache.mutex.Unlock()
	if found && (!cached.rollout.personal || (cached.size == info.Size() && cached.modifiedTime.Equal(info.ModTime()))) {
		return cached.rollout, nil
	}
	scanned, err := readRollout(path)
	if err != nil {
		return rollout{}, err
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	cache.rolloutByPath[path] = cachedRollout{size: info.Size(), modifiedTime: info.ModTime(), rollout: scanned}
	return scanned, nil
}

func (cache *cache) sessionNames(path string) map[string]string {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if cache.names.path == path && cache.names.size == info.Size() && cache.names.modifiedTime.Equal(info.ModTime()) {
		return cache.names.names
	}
	cache.names = cachedNames{path: path, size: info.Size(), modifiedTime: info.ModTime(), names: sessionNamesIn(path)}
	return cache.names.names
}

func (cache *cache) retain(livePaths map[string]bool) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	for path := range cache.rolloutByPath {
		if !livePaths[path] {
			delete(cache.rolloutByPath, path)
		}
	}
}
