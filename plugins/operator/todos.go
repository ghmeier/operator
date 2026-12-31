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
	"github.com/ghmeier/operator/plugins/agentsessions"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

const todoStateKind = "operator-todos"

const todoMark = "☐"

const (
	assignedToOperator = "operator"
	assignedToSession  = "session"
)

const userAssigneeName = "user"

type assignee struct {
	Kind        string `json:"kind,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	SessionName string `json:"session_name,omitempty"`
}

func (to assignee) isUser() bool { return to.Kind == "" }

func (to assignee) name() string {
	switch to.Kind {
	case assignedToOperator:
		return assignedToOperator
	case assignedToSession:
		return to.SessionName
	}
	return userAssigneeName
}

func (to assignee) nameShownToUser() string {
	if to.isUser() {
		return agentsessions.ActorPerson
	}
	return to.name()
}

type todo struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Detail      string    `json:"detail"`
	PullRequest string    `json:"pull_request"`
	Label       string    `json:"label"`
	Assignee    assignee  `json:"assignee,omitzero"`
	RaisedAt    time.Time `json:"raised_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

var errTodoNotOpen = errors.New("not an open to-do")

type todoDocument struct {
	Todos      []todo `json:"todos"`
	LastNumber int    `json:"last_number"`
}

type todoBook struct {
	path       string
	now        func() time.Time
	mutex      sync.Mutex
	todos      []todo
	lastNumber int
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
	book.lastNumber = max(document.LastNumber, highestNumber(document.Todos))
	return book, nil
}

func (book *todoBook) all() []todo {
	book.mutex.Lock()
	defer book.mutex.Unlock()
	return slices.Clone(book.todos)
}

func (book *todoBook) forPullRequest(url string) []todo {
	return slices.DeleteFunc(book.all(), func(open todo) bool { return !open.asksUserAbout(url) })
}

func (book *todoBook) has(url string) bool {
	book.mutex.Lock()
	defer book.mutex.Unlock()
	return slices.ContainsFunc(book.todos, func(open todo) bool { return open.asksUserAbout(url) })
}

func (open todo) asksUserAbout(url string) bool {
	return open.PullRequest == url && open.Assignee.isUser()
}

func (book *todoBook) add(fill func(added *todo)) (todo, error) {
	book.mutex.Lock()
	defer book.mutex.Unlock()
	now := book.now()
	added := todo{ID: book.nextID(), RaisedAt: now, UpdatedAt: now}
	fill(&added)
	return added, book.save(append([]todo{added}, book.todos...))
}

func (book *todoBook) update(id string, change func(open *todo)) (todo, error) {
	book.mutex.Lock()
	defer book.mutex.Unlock()
	index := book.indexOf(id)
	if index < 0 {
		return todo{}, errTodoNotOpen
	}
	updated := slices.Clone(book.todos)
	change(&updated[index])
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
	return "t" + strconv.Itoa(book.lastNumber+1)
}

func highestNumber(todos []todo) int {
	highest := 0
	for _, open := range todos {
		if number, err := strconv.Atoi(strings.TrimPrefix(open.ID, "t")); err == nil {
			highest = max(highest, number)
		}
	}
	return highest
}

func (book *todoBook) save(updated []todo) error {
	lastNumber := max(book.lastNumber, highestNumber(updated))
	if err := plugin.WriteStateFile(book.path, todoDocument{Todos: updated, LastNumber: lastNumber}); err != nil {
		return fmt.Errorf("to-dos could not be saved to %s: %w", book.path, err)
	}
	book.todos, book.lastNumber = updated, lastNumber
	return nil
}

type addTodoInput struct {
	Title       string `json:"title" jsonschema:"one line saying what is to be done, decided, or waited for"`
	Detail      string `json:"detail" jsonschema:"markdown for a reader with no memory of this conversation: what happened, what has to happen, and the exact IDs, URLs, conditions, steps, or question"`
	Assignee    string `json:"assignee,omitempty" jsonschema:"user (the default), operator, or the id of a live session as list_sessions reports it; leave out when updating to keep the current one"`
	PullRequest string `json:"pull_request,omitempty" jsonschema:"the URL of the pull request it is about, as list_pull_requests reports it; leave out when it is about none, or when updating to keep the current one"`
	ID          string `json:"id,omitempty" jsonschema:"the id of an open to-do to update instead of adding another"`
}

type resolveTodoInput struct {
	ID     string `json:"id" jsonschema:"the id of the open to-do"`
	Reason string `json:"reason" jsonschema:"one sentence on why it is done or no longer applies"`
}

func addTodoTool(book *todoBook, tiers []string, publish func(events ...plugin.Event)) plugin.Tool {
	return plugin.Tool{
		Name:        "add_todo",
		Description: "Raises a to-do, which stays on the Operator board, across restarts, until the person marks it done or you resolve it. assignee says whose it is. user (the default): something only the person can do or decide; it also marks its pull request. operator: what you must remember, either a hold and what lifts it, or something you said you would do and what it waits for. A session id: what you are waiting for that session to do; that sends it nothing, so also tell it with message_session. To change an open to-do, pass its id instead of adding a second one about the same thing.",
		Input:       addTodoInput{},
		Run: func(call plugin.ToolCall) plugin.ToolResult {
			input := call.Arguments.(addTodoInput)
			title := strings.TrimSpace(input.Title)
			if title == "" {
				return plugin.ToolError(errors.New("title is required: say in one line what is to be done or decided"))
			}
			label := ""
			if input.PullRequest != "" {
				var err error
				if label, err = labelOfPullRequestInTiers(call, tiers, input.PullRequest); err != nil {
					return plugin.ToolError(err)
				}
			}
			to, err := assigneeNamed(call, input.Assignee)
			if err != nil {
				return plugin.ToolError(err)
			}
			applyInput := func(open *todo) {
				open.Title, open.Detail = title, strings.TrimSpace(input.Detail)
				if input.PullRequest != "" {
					open.PullRequest, open.Label = input.PullRequest, label
				}
				if input.Assignee != "" {
					open.Assignee = to
				}
			}
			if input.ID != "" {
				updated, err := book.update(input.ID, applyInput)
				if err != nil {
					return plugin.ToolError(unknownTodoError(err, input.ID))
				}
				publish(todoEvent(updated, eventTodo, updated.Title))
				return plugin.ToolResult{Value: map[string]any{"id": updated.ID, "updated": true}}
			}
			added, err := book.add(applyInput)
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
		Description: "Removes an open to-do that is done or no longer applies: the problem went away, the events show it was done, or you did what one of yours says.",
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

func assigneeNamed(call plugin.ToolCall, name string) (assignee, error) {
	switch name {
	case "", userAssigneeName:
		return assignee{}, nil
	case assignedToOperator:
		return assignee{Kind: assignedToOperator}, nil
	}
	for _, toolRow := range call.Rows(agentsessions.BoardName) {
		if session := toolRow.Row.(agentsessions.Row).Session; session.ID == name {
			return assignee{Kind: assignedToSession, SessionID: session.ID, SessionName: session.Name}, nil
		}
	}
	return assignee{}, fmt.Errorf("%q cannot be an assignee: use %s, %s, or the id of a live session as list_sessions reports it", name, userAssigneeName, assignedToOperator)
}

func todoEvent(about todo, kind, summary string) plugin.Event {
	switch about.Assignee.Kind {
	case assignedToOperator:
		summary += " (assigned to the operator)"
	case assignedToSession:
		summary += " (assigned to session " + about.Assignee.SessionName + ")"
	}
	return plugin.Event{Board: pluginName, RowKey: about.PullRequest, Kind: kind, Summary: summary, Detail: about.Detail}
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
			return plugin.Effect{Screen: todoScreen(selection, open)}
		},
	}
}

func changesBoard(events []plugin.Event) bool {
	return slices.ContainsFunc(events, func(event plugin.Event) bool {
		return event.Board == pluginName && slices.Contains([]string{eventTodo, eventTodoResolved, eventTodoDone}, event.Kind)
	})
}
