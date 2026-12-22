package operator

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

const todoStateKind = "operator-todos"

const todoMark = "☐"

type todo struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Detail      string    `json:"detail"`
	PullRequest string    `json:"pull_request"`
	Label       string    `json:"label"`
	RaisedAt    time.Time `json:"raised_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

var errTodoNotOpen = errors.New("not an open to-do")

type todoDocument struct {
	Todos []todo `json:"todos"`
}

type todoBook struct {
	path  string
	now   func() time.Time
	mutex sync.Mutex
	todos []todo
}

func openTodoBook(path string, now func() time.Time) (*todoBook, error) {
	book := &todoBook{path: path, now: now}
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return book, nil
	}
	if err != nil {
		return nil, fmt.Errorf("[%s] to-dos cannot be read from %s: %w", pluginName, path, err)
	}
	var document todoDocument
	if err := json.Unmarshal(text, &document); err != nil {
		return nil, fmt.Errorf("[%s] to-dos in %s are not valid JSON: %w", pluginName, path, err)
	}
	book.todos = document.Todos
	return book, nil
}

func (book *todoBook) all() []todo {
	book.mutex.Lock()
	defer book.mutex.Unlock()
	return slices.Clone(book.todos)
}

func (book *todoBook) forPullRequest(url string) []todo {
	return slices.DeleteFunc(book.all(), func(open todo) bool { return open.PullRequest != url })
}

func (book *todoBook) has(url string) bool {
	book.mutex.Lock()
	defer book.mutex.Unlock()
	return slices.ContainsFunc(book.todos, func(open todo) bool { return open.PullRequest == url })
}

func (book *todoBook) add(title, detail, pullRequest, label string) (todo, error) {
	book.mutex.Lock()
	defer book.mutex.Unlock()
	now := book.now()
	added := todo{
		ID: book.nextID(), Title: title, Detail: detail, PullRequest: pullRequest, Label: label,
		RaisedAt: now, UpdatedAt: now,
	}
	return added, book.save(append([]todo{added}, book.todos...))
}

func (book *todoBook) update(id, title, detail, pullRequest, label string) (todo, error) {
	book.mutex.Lock()
	defer book.mutex.Unlock()
	index := book.indexOf(id)
	if index < 0 {
		return todo{}, errTodoNotOpen
	}
	updated := slices.Clone(book.todos)
	updated[index].Title, updated[index].Detail = title, detail
	updated[index].PullRequest, updated[index].Label = pullRequest, label
	updated[index].UpdatedAt = book.now()
	return updated[index], book.save(updated)
}

func (book *todoBook) remove(id string) (todo, error) {
	book.mutex.Lock()
	defer book.mutex.Unlock()
	index := book.indexOf(id)
	if index < 0 {
		return todo{}, errTodoNotOpen
	}
	removed := book.todos[index]
	return removed, book.save(slices.Delete(slices.Clone(book.todos), index, index+1))
}

func (book *todoBook) indexOf(id string) int {
	return slices.IndexFunc(book.todos, func(open todo) bool { return open.ID == id })
}

func (book *todoBook) nextID() string {
	highest := 0
	for _, open := range book.todos {
		if number, err := strconv.Atoi(strings.TrimPrefix(open.ID, "t")); err == nil {
			highest = max(highest, number)
		}
	}
	return "t" + strconv.Itoa(highest+1)
}

func (book *todoBook) save(updated []todo) error {
	if err := plugin.WriteStateFile(book.path, todoDocument{Todos: updated}); err != nil {
		return fmt.Errorf("to-dos could not be saved to %s: %w", book.path, err)
	}
	book.todos = updated
	return nil
}

type addTodoInput struct {
	Title       string `json:"title" jsonschema:"one line saying what the person has to do or decide"`
	Detail      string `json:"detail" jsonschema:"markdown that stands on its own: what happened, why it needs the person, and the exact steps or the question"`
	PullRequest string `json:"pull_request,omitempty" jsonschema:"the URL of the pull request it is about, as list_pull_requests reports it; leave out when it is about none"`
	ID          string `json:"id,omitempty" jsonschema:"the id of an open to-do to update instead of adding another"`
}

type resolveTodoInput struct {
	ID     string `json:"id" jsonschema:"the id of the open to-do"`
	Reason string `json:"reason" jsonschema:"one sentence on why it no longer needs the person"`
}

func addTodoTool(book *todoBook, tiers []string, publish func(events ...plugin.Event)) plugin.Tool {
	return plugin.Tool{
		Name:        "add_todo",
		Description: "Raises a to-do for something only the person can do or decide. It stays on the Operator board, and as a mark on its pull request, until the person marks it done or you resolve it, and it survives restarting opr. The detail must stand on its own, because the person may read it hours later. To change an open to-do, pass its id instead of adding a second one about the same thing.",
		Input:       addTodoInput{},
		Run: func(call plugin.ToolCall) plugin.ToolResult {
			input := call.Arguments.(addTodoInput)
			title := strings.TrimSpace(input.Title)
			if title == "" {
				return plugin.ToolError(errors.New("title is required: say in one line what the person has to do or decide"))
			}
			label := ""
			if input.PullRequest != "" {
				var err error
				if label, err = labelOfPullRequestInTiers(call, tiers, input.PullRequest); err != nil {
					return plugin.ToolError(err)
				}
			}
			detail := strings.TrimSpace(input.Detail)
			if input.ID != "" {
				updated, err := book.update(input.ID, title, detail, input.PullRequest, label)
				if err != nil {
					return plugin.ToolError(unknownTodoError(err, input.ID))
				}
				publish(todoEvent(updated, eventTodo, updated.Title))
				return plugin.ToolResult{Value: map[string]any{"id": updated.ID, "updated": true}}
			}
			added, err := book.add(title, detail, input.PullRequest, label)
			if err != nil {
				return plugin.ToolError(err)
			}
			publish(todoEvent(added, eventTodo, added.Title))
			return plugin.ToolResult{Value: map[string]any{"id": added.ID, "added": true}}
		},
	}
}

func resolveTodoTool(book *todoBook, publish func(events ...plugin.Event)) plugin.Tool {
	return plugin.Tool{
		Name:        "resolve_todo",
		Description: "Removes an open to-do that no longer needs the person, because the problem went away or the events show that they did it.",
		Input:       resolveTodoInput{},
		Run: func(call plugin.ToolCall) plugin.ToolResult {
			input := call.Arguments.(resolveTodoInput)
			reason := strings.TrimSpace(input.Reason)
			if reason == "" {
				return plugin.ToolError(errors.New("reason is required: say in one sentence why the to-do no longer applies"))
			}
			resolved, err := book.remove(input.ID)
			if err != nil {
				return plugin.ToolError(unknownTodoError(err, input.ID))
			}
			publish(todoEvent(resolved, eventTodoResolved, resolved.Title+" — "+reason))
			return plugin.ToolResult{Value: map[string]any{"id": resolved.ID, "resolved": true}}
		},
	}
}

func unknownTodoError(err error, id string) error {
	if errors.Is(err, errTodoNotOpen) {
		return fmt.Errorf("%q is not an open to-do; the prompt lists them", id)
	}
	return err
}

func labelOfPullRequestInTiers(call plugin.ToolCall, tiers []string, url string) (string, error) {
	for _, toolRow := range call.Rows(pullrequests.BoardName) {
		row := toolRow.Row.(pullrequests.Row)
		if row.PullRequest.URL != url {
			continue
		}
		label := row.PullRequest.Label()
		if !inTiers(row, tiers) {
			return "", fmt.Errorf("%s is outside [%s] tiers, so the operator agent does not raise to-dos for it", label, pluginName)
		}
		return label, nil
	}
	return "", fmt.Errorf("%q is not a pull request on the board; list_pull_requests has the open ones", url)
}

func todoEvent(about todo, kind, summary string) plugin.Event {
	return plugin.Event{Board: pluginName, RowKey: about.PullRequest, Kind: kind, Summary: summary}
}

func todoColumn(book *todoBook) plugin.Column {
	return plugin.Column{
		Header: "To-do",
		Within: pullrequests.StateColumn,
		Cell: func(row plugin.Row, _ any) []ui.Segment {
			if book.has(row.Key()) {
				return ui.PlainSegments(todoMark)
			}
			return nil
		},
	}
}

func todoAction(book *todoBook) plugin.Action {
	return plugin.Action{
		Key:   "w",
		Label: "operator to-dos",
		Applies: func(selection plugin.Selection) bool {
			return book.has(selection.Row.Key())
		},
		Run: func(selection plugin.Selection) plugin.Effect {
			open := book.forPullRequest(selection.Row.Key())
			if len(open) == 0 {
				return plugin.Effect{Notice: "The to-do is done"}
			}
			shown := todoDetail(open)
			return plugin.Effect{Screen: plugin.NewDetailScreen(selection, shown.header, shown.body)}
		},
	}
}

func changesBoard(events []plugin.Event) bool {
	return slices.ContainsFunc(events, func(event plugin.Event) bool {
		return event.Board == pluginName && slices.Contains([]string{eventTodo, eventTodoResolved, eventTodoDone}, event.Kind)
	})
}
