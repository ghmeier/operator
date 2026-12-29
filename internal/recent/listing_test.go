package recent

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestListingAsksAgainAfterAFailedListing(t *testing.T) {
	listing := NewListing[string](time.Minute, time.Now)
	offline := errors.New("offline")
	want := []string{"storefront"}

	_, failure := listing.Get(func() ([]string, error) { return nil, offline })
	items, err := listing.Get(func() ([]string, error) { return want, nil })

	if failure != offline || err != nil || !slices.Equal(items, want) {
		t.Errorf("failure = %v, items = %v, err = %v, want %v", failure, items, err, want)
	}
}

func TestListingKeepsItsItemsWhenACallerChangesThem(t *testing.T) {
	listing := NewListing[string](time.Minute, time.Now)
	list := func() ([]string, error) { return []string{"storefront", "billing"}, nil }
	first, _ := listing.Get(list)
	want := slices.Clone(first)

	slices.Reverse(first)
	second, _ := listing.Get(list)

	if !slices.Equal(second, want) {
		t.Errorf("items = %v, want %v", second, want)
	}
}
