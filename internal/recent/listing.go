package recent

import (
	"slices"
	"sync"
	"time"
)

type Listing[Item any] struct {
	mutex    sync.Mutex
	lifetime time.Duration
	now      func() time.Time
	items    []Item
	listedAt time.Time
	listed   bool
}

func NewListing[Item any](lifetime time.Duration, now func() time.Time) *Listing[Item] {
	return &Listing[Item]{lifetime: lifetime, now: now}
}

func (listing *Listing[Item]) Get(list func() ([]Item, error)) ([]Item, error) {
	listing.mutex.Lock()
	defer listing.mutex.Unlock()
	if !listing.listed || listing.now().Sub(listing.listedAt) >= listing.lifetime {
		items, err := list()
		if err != nil {
			return nil, err
		}
		listing.items, listing.listedAt, listing.listed = items, listing.now(), true
	}
	return slices.Clone(listing.items), nil
}

func (listing *Listing[Item]) Forget() {
	listing.mutex.Lock()
	defer listing.mutex.Unlock()
	listing.listed = false
}
