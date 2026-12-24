package agentsessions

import (
	"slices"
	"sync"
	"time"
)

const rememberedSessionsLifetime = 10 * time.Minute

type sessionMemory struct {
	mutex    sync.Mutex
	listings map[string]rememberedListing
}

type rememberedListing struct {
	sessions []Session
	listedAt time.Time
}

func (memory *sessionMemory) remember(source string, sessions []Session, listedAt time.Time) {
	if memory == nil {
		return
	}
	memory.mutex.Lock()
	defer memory.mutex.Unlock()
	if memory.listings == nil {
		memory.listings = map[string]rememberedListing{}
	}
	memory.listings[source] = rememberedListing{sessions: slices.Clone(sessions), listedAt: listedAt}
}

func (memory *sessionMemory) recall(source string, now time.Time) []Session {
	if memory == nil {
		return nil
	}
	memory.mutex.Lock()
	defer memory.mutex.Unlock()
	listing := memory.listings[source]
	if now.Sub(listing.listedAt) > rememberedSessionsLifetime {
		return nil
	}
	return slices.Clone(listing.sessions)
}
