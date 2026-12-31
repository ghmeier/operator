package operator

import (
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
)

const timestampLayout = "2006-01-02 15:04:05"

func todoScreen(selection plugin.Selection, todos []todo) plugin.Screen {
	titles := make([]string, len(todos))
	var body strings.Builder
	for index, open := range todos {
		titles[index] = open.Title
		if len(todos) > 1 {
			body.WriteString("## " + open.Title + "\n\n")
		}
		body.WriteString(open.Detail + "\n\n")
		if open.PullRequest != "" {
			body.WriteString(open.PullRequest + "\n\n")
		}
		body.WriteString("Assigned to " + open.Assignee.nameShownToUser() + "\n\n")
		body.WriteString("Raised at " + open.RaisedAt.Local().Format(timestampLayout) + "\n\n")
		if !open.UpdatedAt.Equal(open.RaisedAt) {
			body.WriteString("Updated at " + open.UpdatedAt.Local().Format(timestampLayout) + "\n\n")
		}
	}
	header := strings.Join(titles, " · ")
	if todos[0].Label != "" {
		header += " · " + todos[0].Label
	}
	return plugin.NewDetailScreen(selection, header, body.String())
}
