package operator

import (
	"errors"
	"slices"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

const BoardName = pluginName

const chatBoardName = pluginName + "_chat"

const tabTitle = "Operator"

const (
	sectionPause = iota
	sectionTodos
)

type todoRow struct{ todo }

func (row todoRow) Key() string { return "todo-" + row.ID }

type pausedRow struct{ since time.Time }

func (pausedRow) Key() string { return "paused" }

type operatorBoard struct {
	loop               *turnLoop
	todos              *todoBook
	readOnly           func(name string) bool
	publish            func(events ...plugin.Event)
	pullRequestPrefill func(url string) string
}

func (board *operatorBoard) load() ([]plugin.Row, error) {
	var rows []plugin.Row
	if paused, since := board.loop.pauseState(); paused {
		rows = append(rows, pausedRow{since: since})
	}
	todos := board.todos.all()
	slices.SortStableFunc(todos, userTodosFirst)
	for _, open := range todos {
		rows = append(rows, todoRow{open})
	}
	return rows, nil
}

func userTodosFirst(first, second todo) int {
	switch {
	case first.Assignee.isUser() == second.Assignee.isUser():
		return 0
	case first.Assignee.isUser():
		return -1
	}
	return 1
}

func assigneeCell(row plugin.Row, _ any) []ui.Segment {
	open, isTodo := row.(todoRow)
	if !isTodo {
		return nil
	}
	switch open.Assignee.Kind {
	case assignedToOperator:
		return ui.PlainSegments(assignedToOperator)
	case assignedToSession:
		return ui.PlainSegments(open.Assignee.SessionName)
	}
	return ui.PlainSegments("you")
}

func section(row plugin.Row) int {
	switch row.(type) {
	case pausedRow:
		return sectionPause
	}
	return sectionTodos
}

func (board *operatorBoard) chatSpec() plugin.Board {
	return plugin.Board{
		Name:   chatBoardName,
		Title:  "Chat",
		Tab:    tabTitle,
		Weight: 2,
		Screen: func(selection plugin.Selection) plugin.Screen {
			return newChatScreen(selection, board.loop, board.readOnly)
		},
	}
}

func (board *operatorBoard) todosSpec() plugin.Board {
	return plugin.Board{
		Name:    BoardName,
		Title:   "To-dos",
		Tab:     tabTitle,
		Weight:  1,
		RowNoun: "to-dos",
		Load:    board.load,
		Section: section,
		Columns: []plugin.Column{
			{Header: "Time", Cell: func(row plugin.Row, _ any) []ui.Segment {
				return ui.PlainSegments(eventTime(timeOf(row), time.Now()))
			}},
			{Header: "Assignee", MaxWidth: 24, Cell: assigneeCell},
			{Header: "Pull request", MaxWidth: 40, Cell: func(row plugin.Row, _ any) []ui.Segment {
				if row, isTodo := row.(todoRow); isTodo {
					return ui.PlainSegments(row.Label)
				}
				return nil
			}},
			{Header: "To-do", Wrap: true, Cell: func(row plugin.Row, _ any) []ui.Segment {
				if row, isTodo := row.(todoRow); isTodo {
					return ui.PlainSegments(row.Title)
				}
				return ui.PlainSegments("Paused: events keep queueing and no turn starts. Press p to resume.")
			}},
		},
		Actions: []plugin.Action{
			{Key: "enter", Label: "view", Run: board.view},
			{Key: "p", WithoutRow: true, Label: "pause / resume", Run: func(plugin.Selection) plugin.Effect {
				if board.loop.togglePause() {
					return plugin.Effect{Notice: "Operator paused", Refresh: true}
				}
				return plugin.Effect{Notice: "Operator resumed", Refresh: true, Then: wakeChat}
			}},
			{Key: "x", Label: "done", Applies: isTodoRow, Run: board.markDone},
			board.messageAboutTodo(),
		},
	}
}

func timeOf(row plugin.Row) time.Time {
	switch row := row.(type) {
	case todoRow:
		return row.RaisedAt
	case pausedRow:
		return row.since
	}
	return time.Time{}
}

func isTodoRow(selection plugin.Selection) bool {
	_, isTodo := selection.Row.(todoRow)
	return isTodo
}

func (board *operatorBoard) view(selection plugin.Selection) plugin.Effect {
	switch row := selection.Row.(type) {
	case todoRow:
		return plugin.Effect{Screen: todoScreen(selection, []todo{row.todo})}
	}
	return plugin.Effect{}
}

func (board *operatorBoard) markDone(selection plugin.Selection) plugin.Effect {
	row := selection.Row.(todoRow)
	done, err := board.todos.remove(row.ID)
	if errors.Is(err, errTodoNotOpen) {
		return plugin.Effect{Notice: "The to-do is already gone", Refresh: true}
	}
	if err != nil {
		return plugin.Effect{Notice: err.Error()}
	}
	summary := done.Title
	if !done.Assignee.isUser() {
		summary = "removed by the user, not reported as done: " + summary
	}
	board.publish(todoEvent(done, eventTodoDone, summary))
	return plugin.Effect{Notice: "To-do done", Refresh: true}
}

func (board *operatorBoard) messageAboutTodo() plugin.Action {
	action := messageAction(board.loop, func(row plugin.Row) string {
		about := row.(todoRow)
		opening := "About to-do " + about.ID + ": " + about.Title + "\n"
		if about.PullRequest != "" && board.pullRequestPrefill != nil {
			opening += board.pullRequestPrefill(about.PullRequest)
		}
		return opening
	})
	action.Applies = isTodoRow
	return action
}
