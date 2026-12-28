package pullrequests

import (
	"sync"
	"time"
)

const rememberedListLifetime = time.Hour

type rememberedListCache struct {
	now     func() time.Time
	mutex   sync.Mutex
	entries map[string]rememberedList
}

type rememberedList struct {
	values   []string
	listedAt time.Time
}

func newRememberedListCache(now func() time.Time) *rememberedListCache {
	if now == nil {
		now = time.Now
	}
	return &rememberedListCache{now: now, entries: map[string]rememberedList{}}
}

func (cache *rememberedListCache) lookup(key string) (values []string, fresh bool) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	entry, found := cache.entries[key]
	return entry.values, found && cache.now().Sub(entry.listedAt) < rememberedListLifetime
}

func (cache *rememberedListCache) remember(key string, values []string) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	cache.entries[key] = rememberedList{values: values, listedAt: cache.now()}
}
