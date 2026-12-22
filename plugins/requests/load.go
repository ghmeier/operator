package requests

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"github.com/ghmeier/operator/internal/plugin"
)

type configuredProvider struct {
	name     string
	provider Provider
	kept     []keptListing
}

type keptListing struct {
	listed   bool
	requests []Request
}

// A request missing from a load counts as closed, so a source that fails answers with what it listed
// last. A source listed for the first time brings requests that are not new, so they are made silent.
func (configured *configuredProvider) take(listings []Listing, silent map[string]bool) (requests []Request, errs []error) {
	if configured.kept == nil {
		configured.kept = make([]keptListing, len(listings))
	}
	for index, listing := range listings {
		kept := &configured.kept[index]
		switch {
		case listing.Err != nil:
			errs = append(errs, fmt.Errorf("%s: %w", configured.name, listing.Err))
		case !kept.listed:
			for _, request := range listing.Requests {
				silent[request.URL] = true
			}
			fallthrough
		default:
			*kept = keptListing{listed: true, requests: listing.Requests}
		}
		requests = append(requests, kept.requests...)
	}
	return requests, errs
}

type requestsBoard struct {
	cloneRoot string
	mutex     sync.Mutex
	providers []*configuredProvider
	silent    map[string]bool
}

func (board *requestsBoard) load() ([]plugin.Row, error) {
	listings := make([][]Listing, len(board.providers))
	var group sync.WaitGroup
	for index, configured := range board.providers {
		group.Go(func() {
			listings[index] = configured.provider.Listings()
		})
	}
	group.Wait()

	board.mutex.Lock()
	defer board.mutex.Unlock()
	board.silent = map[string]bool{}
	var requests []Request
	var errs []error
	found := map[string]bool{}
	for index, configured := range board.providers {
		taken, failures := configured.take(listings[index], board.silent)
		errs = append(errs, failures...)
		for _, request := range taken {
			if !found[request.URL] {
				found[request.URL] = true
				requests = append(requests, request)
			}
		}
	}
	slices.SortStableFunc(requests, func(left, right Request) int {
		return cmp.Or(right.Updated.Compare(left.Updated), cmp.Compare(left.URL, right.URL))
	})
	rows := make([]plugin.Row, len(requests))
	for index, request := range requests {
		rows[index] = board.newRow(request)
	}
	return rows, errors.Join(errs...)
}

func (board *requestsBoard) newRow(request Request) Row {
	return Row{Request: request, Checkout: filepath.Join(board.cloneRoot, shortRepository(request.Repository))}
}

func (board *requestsBoard) restoreRows(saved []byte) ([]plugin.Row, error) {
	restored, err := plugin.RestoreRows[Row](saved)
	if err != nil {
		return nil, err
	}
	for index, row := range restored {
		restored[index] = board.newRow(row.(Row).Request)
	}
	return restored, nil
}
