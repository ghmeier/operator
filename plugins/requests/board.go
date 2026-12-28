package requests

import (
	"cmp"
	"fmt"
	"path"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/internal/ui"
)

const (
	noValue = "none"
	noLabel = "no label"
	noOwner = "no owner"
)

func requestOf(row plugin.Row) Request { return row.(Row).Request }

func (board *requestsBoard) spec(display plugin.Display) plugin.Board {
	return plugin.Board{
		Name:    BoardName,
		Title:   "Requests",
		RowNoun: "requests",
		Display: display,
		Load:    board.load,
		Restore: board.restoreRows,
		Changes: board.changes,
		Columns: []plugin.Column{
			plugin.TextColumn("Request", 0, false, func(row plugin.Row) string { return requestOf(row).ID }),
			plugin.TextColumn("Type", 12, false, func(row plugin.Row) string { return requestOf(row).Type }),
			plugin.TextColumn("Title", 0, true, func(row plugin.Row) string { return requestOf(row).Title }),
			plugin.TextColumn("Repository", 20, false, func(row plugin.Row) string { return path.Base(requestOf(row).Repository) }),
			plugin.TextColumn("Status", 16, false, func(row plugin.Row) string { return requestOf(row).Status }),
			plugin.TextColumn("Owner", 20, false, func(row plugin.Row) string { return strings.Join(requestOf(row).Owners, ", ") }),
			plugin.TextColumn("Labels", 30, false, func(row plugin.Row) string { return strings.Join(requestOf(row).Labels, ", ") }),
			plugin.TextColumn("Updated", 0, false, func(row plugin.Row) string { return updatedAge(requestOf(row)) }),
		},
		Actions: []plugin.Action{
			{Key: "enter", Label: "view", Run: view},
			{Key: "o", Label: "open", Run: openInBrowser},
		},
		Facets: []plugin.Facet{
			{
				Title:           "Repositories",
				OptionsFromRows: true,
				Value:           func(row plugin.Row) string { return requestOf(row).Repository },
			},
			{
				Title:           "Type",
				OptionsFromRows: true,
				Value:           func(row plugin.Row) string { return cmp.Or(requestOf(row).Type, noValue) },
			},
			{
				Title:           "Status",
				OptionsFromRows: true,
				Value:           func(row plugin.Row) string { return cmp.Or(requestOf(row).Status, noValue) },
			},
			{
				Title:           "Owner",
				OptionsFromRows: true,
				Values:          func(row plugin.Row) []string { return orPlaceholder(requestOf(row).Owners, noOwner) },
			},
			{
				Title:           "Labels",
				OptionsFromRows: true,
				Values:          func(row plugin.Row) []string { return orPlaceholder(requestOf(row).Labels, noLabel) },
			},
		},
	}
}

func orPlaceholder(values []string, placeholder string) []string {
	if len(values) == 0 {
		return []string{placeholder}
	}
	return values
}

func updatedAge(request Request) string {
	if request.Updated.IsZero() {
		return ""
	}
	return ui.AgeText(request.Updated)
}

func view(selection plugin.Selection) plugin.Effect {
	return plugin.Effect{Screen: newRequestScreen(selection, requestOf(selection.Row))}
}

func openRequest(selection plugin.Selection, value any) plugin.Screen {
	return newRequestScreen(selection, value.(Request))
}

func newRequestScreen(selection plugin.Selection, request Request) plugin.Screen {
	facts := []string{request.ID}
	if request.Status != "" {
		facts = append(facts, request.Status)
	}
	facts = append(facts, request.URL)
	body := fmt.Sprintf("%s\n\n%s", strings.Join(facts, " · "), request.Body)
	return plugin.NewDetailScreen(selection, request.Title, body)
}

func openInBrowser(selection plugin.Selection) plugin.Effect {
	url := requestOf(selection.Row).URL
	return plugin.Effect{Command: func() error { return shell.OpenURL(url) }}
}
