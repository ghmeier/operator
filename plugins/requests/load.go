package requests

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

type configuredProvider struct {
	name       string
	provider   Provider
	lastListed map[int][]Request
}

func (configured *configuredProvider) latestRequests(listings []Listing, fromFirstListing map[string]bool) (requests []Request, errs []error) {
	for source, listing := range listings {
		if listing.Err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", configured.name, listing.Err))
		} else {
			if _, listedBefore := configured.lastListed[source]; !listedBefore {
				for _, request := range listing.Requests {
					fromFirstListing[request.URL] = true
				}
			}
			configured.lastListed[source] = listing.Requests
		}
		requests = append(requests, configured.lastListed[source]...)
	}
	return requests, errs
}

type requestsBoard struct {
	cloneRoot        string
	checkouts        plugin.Checkouts
	mutex            sync.Mutex
	providers        []*configuredProvider
	fromFirstListing map[string]bool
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
	board.fromFirstListing = map[string]bool{}
	var requests []Request
	var errs []error
	found := map[string]bool{}
	for index, configured := range board.providers {
		latest, failures := configured.latestRequests(listings[index], board.fromFirstListing)
		errs = append(errs, failures...)
		for _, request := range latest {
			if !found[request.URL] {
				found[request.URL] = true
				requests = append(requests, request)
			}
		}
	}
	slices.SortStableFunc(requests, func(left, right Request) int {
		return cmp.Or(right.Updated.Compare(left.Updated), cmp.Compare(left.URL, right.URL))
	})
	if len(errs) > 0 && !board.anyListingKnown() {
		return nil, errors.Join(errs...)
	}
	rows := make([]plugin.Row, len(requests))
	for index, request := range requests {
		rows[index] = board.newRow(request)
	}
	return rows, errors.Join(errs...)
}

func (board *requestsBoard) anyListingKnown() bool {
	return slices.ContainsFunc(board.providers, func(configured *configuredProvider) bool { return len(configured.lastListed) > 0 })
}

func (board *requestsBoard) newRow(request Request) Row {
	request.Title = oneLine(request.Title)
	request.Type = oneLine(request.Type)
	request.Status = oneLine(request.Status)
	request.Owners = eachOnOneLine(request.Owners)
	request.Labels = eachOnOneLine(request.Labels)
	return Row{Request: request, Checkout: board.checkouts.Directory(request.Repository, board.cloneRoot)}
}

func eachOnOneLine(texts []string) []string {
	cleaned := slices.Clone(texts)
	for index, text := range cleaned {
		cleaned[index] = oneLine(text)
	}
	return cleaned
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(ui.Printable(text)), " ")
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
