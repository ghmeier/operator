package recent

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestListingAsksAgainAfterAFailedListing(t *testing.T) {
	listing := NewListing[string](time.Minute, time.Now)
	listing.Get(func() ([]string, error) { return nil, errors.New("offline") })
	want := []string{"storefront"}

	items, err := listing.Get(func() ([]string, error) { return want, nil })

	if err != nil || !slices.Equal(items, want) {
		t.Errorf("items = %v, err = %v, want %v", items, err, want)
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
