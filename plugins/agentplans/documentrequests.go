package agentplans

import (
	"fmt"
	"slices"
	"sync"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/repositoryname"
	"github.com/ghmeier/operator/internal/ui"
	"github.com/ghmeier/operator/plugins/requests"
)

const (
	requestsHeader   = "Requests"
	openRequestKey   = "R"
	shownRequests    = 2
	requestsMaxWidth = 40
)

type documentRequests struct {
	mutex      sync.Mutex
	byCheckout map[string]map[string][]requests.Request
}

func newDocumentRequests() *documentRequests {
	return &documentRequests{byCheckout: map[string]map[string][]requests.Request{}}
}

func (linked *documentRequests) remember(checkoutName string, byDocument map[string][]requests.Request) {
	linked.mutex.Lock()
	defer linked.mutex.Unlock()
	linked.byCheckout[checkoutName] = byDocument
}

func (linked *documentRequests) of(row plugin.Row) []requests.Request {
	linked.mutex.Lock()
	defer linked.mutex.Unlock()
	return linked.byCheckout[row.(Row).Repository][row.Key()]
}

func shortestID(request requests.Request, repository string) string {
	if request.ShortID != "" && repositoryname.Same(request.KeyRepository, repository) {
		return request.ShortID
	}
	return request.ID
}

func (linked *documentRequests) column() plugin.Column {
	return plugin.Column{
		Header:   requestsHeader,
		MaxWidth: requestsMaxWidth,
		Cell: func(row plugin.Row, _ any) []ui.Segment {
			found := linked.of(row)
			var segments []ui.Segment
			for index, request := range found[:min(len(found), shownRequests)] {
				text := shortestID(request, row.(Row).Repository)
				if index > 0 {
					text = " " + text
				}
				segments = append(segments, ui.Segment{Text: text})
			}
			if rest := len(found) - shownRequests; rest > 0 {
				segments = append(segments, ui.Segment{Text: fmt.Sprintf(" +%d", rest), Style: ui.DimStyle})
			}
			return segments
		},
	}
}

func (linked *documentRequests) openAction(openerFor func(kind string) (plugin.Opener, bool)) plugin.Action {
	return plugin.Action{
		Key:     openRequestKey,
		Label:   "request",
		Applies: func(selection plugin.Selection) bool { return len(linked.of(selection.Row)) > 0 },
		Run: func(selection plugin.Selection) plugin.Effect {
			found := linked.of(selection.Row)
			if len(found) == 1 {
				return openRequest(selection, found[0], openerFor)
			}
			labels := make([]string, len(found))
			for index, request := range found {
				labels[index] = request.ID + ": " + request.Title
			}
			return plugin.Effect{Choice: &plugin.Choice{
				Question: "Open which request?",
				Options:  plugin.UnkeyedOptions(labels),
				Menu:     true,
				Pick: func(label string) plugin.Effect {
					return openRequest(selection, found[slices.Index(labels, label)], openerFor)
				},
			}}
		},
	}
}

func openRequest(selection plugin.Selection, request requests.Request, openerFor func(kind string) (plugin.Opener, bool)) plugin.Effect {
	open, canShow := openerFor(requests.RequestKind)
	requestSelection, listed := selection.On(requests.BoardName, requests.Row{Request: request}.Key())
	if !canShow || !listed {
		return plugin.Effect{Notice: "The request is no longer listed"}
	}
	return requestSelection.Open(open(requestSelection, request))
}
