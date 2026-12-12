---
title: Replace watcher suggestions with a to-do list
status: active
tags: [watcher]
created: 2026-12-12
updated: 2026-12-12
next_step: Merge #70 once CI passes, then review a week of watcher transcripts for to-do noise.
---
# Replace watcher suggestions with a to-do list

## Goal

The watcher raises what needs the user (a decision, a manual step after a deploy, a question
a session passed up, something the watcher cannot do itself) as a to-do that stays on the
Watcher tab until the user marks it done or the watcher resolves it. To-dos survive
restarting prs. The `suggest` tool, the Suggestions pane, and routine "CI passed, mark it
ready" advice go away.

## Why (from the watcher's transcripts, 2026-12-05 to 2026-12-12)

- 1,095 turns; 453 took an action. `suggest` was called 35 times: 33 "ready", 2 "merge".
  About a third repeated an earlier suggestion for the same pull request after a push
  cleared it (#21693 four times, #21691 and #21703 three times each).
- 90 turn summaries asked something of the user in prose, which `suggest` cannot express:
  decisions (retarget #21643, fold the follow-up into #21719, keep the IAM tags on
  infrastructure #448), manual steps (Retool changes after #21694, the backfill after
  #21772, AWS checks that need the user's MFA code), session questions (remove
  `OpportunityCompetitors` on #21703), and things the watcher cannot do (turn off
  auto-merge, request reviewers, a failed deploy on main).
- Because chat scrolls, the watcher restates open questions turn after turn ("#21721 is
  still waiting for your decision").

## Approach

All of it lives in `plugins/watcher`, except two small host exports for the state file.

**Store.** `todoBook` replaces `suggestionBook` (in `todos.go`, which replaces
`suggestions.go`). A to-do:

```go
type todo struct {
	ID          string    `json:"id"`           // short, stable, e.g. "t7"; next number after the highest stored
	Title       string    `json:"title"`        // one line
	Detail      string    `json:"detail"`       // markdown: what, why, exact steps or the question
	PullRequest string    `json:"pull_request"` // optional URL; must be on the pull request board when given
	Label       string    `json:"label"`        // pullRequest.Label() captured when added, for display
	RaisedAt    time.Time `json:"raised_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
```

The book holds open to-dos only, guarded by a mutex, and writes the whole list after every
change. It loads the file in `Setup`; a missing file is an empty list, and an invalid file
is a `Setup` error that names the path.

**Host: plugin state files.** The host already keeps its own state in
`config.StateDirectory()`, one file per kind keyed by the configuration path
(`stateFilePath` and `writeAtomically` in `internal/plugin/feedstate.go`, used by feeds and
by `savedboards.go`). `Board.Restore` is not the right home for to-dos: it is a display
cache that the next `Load` replaces, and the book is the source of truth. So expose the
existing pieces to plugins instead of a parallel helper:

- `func (host *Host) StatePath(kind string) (string, error)` returns
  `stateFilePath(kind, <configuration path>)`. The watcher uses kind `"watcher-todos"`.
- Export `writeAtomically` as `WriteStateFile(path string, document any) error` (rename
  only; feeds and saved boards keep calling it).

Tests already replace `stateDirectory` in `internal/plugin`; the watcher tests use a host
built the same way (check `plugintest` for a helper; add one there if missing) so the file
lands in `t.TempDir()`. Writing synchronously on each change is fine; to-dos change a few
times an hour.

**Tools** (replace `suggest`):

- `add_todo` with `title`, `detail`, optional `pull_request`, optional `id`. Without `id` it
  adds a to-do; with the `id` of an open to-do it replaces that to-do's title, detail, and
  pull request and sets `UpdatedAt`. Errors: empty title; unknown id; a pull request URL
  that is not on the board; a pull request outside `[watcher] tiers` (as `suggest` does
  today). Returns `{"id": ..., "added": true}` or `{"id": ..., "updated": true}`, and
  publishes a `watcher_todo` event with the title as the summary.
- `resolve_todo` with `id` and `reason` (one sentence). Removes it, and publishes a
  `watcher_todo_resolved` event naming the title and reason. Error on unknown id.

Tool descriptions say: a to-do is for something only the user can do or decide; the detail
must stand on its own (the user may read it hours later); update the open to-do rather than
adding a second one about the same thing.

**Prompt.** `promptFor` gains the open to-dos, after the events:
`Your open to-dos for the user:` then one line each, `t7 [#21721] Answer cckl's question on
LexicalEditor.tsx`. Omitted when there are none. This lets the watcher update and resolve
without a list tool, and stops it raising duplicates.

**Instructions** (`fixedInstructions`): replace the `suggest` rule with:

- You cannot mark a pull request ready for review, merge it, turn off auto-merge, or
  request reviewers, and must not try another way. When the user has to decide or do
  something, including a question a session asks the user, a manual step after a merge or
  deploy, or one of those actions, raise it with add_todo, with the steps or the question
  in the detail. Do not raise a to-do only because a draft's CI passed or a pull request
  was approved; raise one for marking ready or merging only when there is a reason beyond
  that, such as an order to merge in, a timing window, or auto-merge that was turned off
  by hand.
- Each turn lists your open to-dos. When one no longer applies, or the events show the user
  did it, call resolve_todo. Update a to-do instead of raising another about the same
  thing, and do not restate open to-dos in your summary.

**Watcher tab.** The Suggestions pane becomes `To-dos` (`RowNoun: "to-dos"`), same weight
and paused row. Columns: `Time` (`RaisedAt`, date when not today, like `eventTime`),
`Pull request` (label), `To-do` (title, wrapped). Actions on a to-do row:

- `enter`: the detail screen: header `title · label`, body = detail, then the URL, then
  "Raised at …" (and "Updated at …" when different).
- `x` done: removes it and publishes `watcher_todo_done` with the title as summary and the
  detail as `Detail`. This wakes the watcher like any event, so a to-do such as "tell me
  when #21628 is in production" lets it continue. Users can silence it with
  `ignored_events`. Notice: "To-do done".
- `C` message watcher: reuses `messageAction` with a prefill of
  `About to-do t7: <title>\n` plus the pull request prefill line when it has one.

**Pull request board.** `suggestionColumn` becomes `todoColumn`: header `To-do`, same
`Within: pullrequests.StateColumn`, mark `☐` when an open to-do names the row. The `w`
action opens the detail screen for that pull request's to-dos (several stacked as `##`
sections, as `suggestionDetail` does today); label "watcher to-dos".

**Removed:** `suggest`, `suggestion*`, `eventSuggested`, `clearMadeBefore` and the
auto-clearing on pull request change (the watcher resolves instead), `actionReady` and
`actionMerge`. `changesBoard` refreshes the pane on `watcher_todo`,
`watcher_todo_resolved`, and `watcher_todo_done`.

**Docs.** README's watcher section and the starter config comments in `internal/config`
that mention suggestions; the `ignored_events` docs list the three new kinds. Check the
events plugin and the MCP read-only tool list for `suggest` by name.

## Steps

1. **Branch `watcher-todos` from `main`** (done: #70, verified locally 2026-12-12): everything above in one change, since the tool,
   pane, column, and prompt only make sense together. Verify: `go vet ./... && gofmt -l .
   && go test -race ./...`; `XDG_STATE_HOME=<temporary directory> go run . --config
   <temporary file> --once` with the watcher enabled. Tests, by behavior:
   - `add_todo` then `resolve_todo` through the real tool server path round-trips and the
     pane shows then drops the row (extend the existing board tests' helpers).
   - `add_todo` with an existing id updates in place rather than adding a row.
   - A book written by one instance loads in a new one (persistence across restarts).
   - `x` publishes `watcher_todo_done` carrying the title.
   - `promptFor` lists open to-dos with id and label.
   - `add_todo` rejects a pull request outside the tiers (port the existing suggest test).

## Risks

- **The watcher over-raises to-dos** the way it over-suggested. The instructions narrow
  ready/merge, and the open list in every prompt discourages duplicates. Check a week of
  transcripts after it ships; tighten the instructions if the pane fills with noise.
- **Stale to-dos** now that nothing auto-clears on push. The watcher sees the events and its
  open list each turn; `x` is the fallback. If stale ones pile up, add a cleanup when the
  pull request leaves the board (merged or closed), done where the event arrives.
- **`watcher_todo_done` wakes a turn** each time. That is the point for "tell me when"
  to-dos; `ignored_events` covers users who don't want it.

## Notes and decisions

- 2026-12-12: User chose persistence to disk, a done event that reaches the watcher, and
  ready/merge to-dos only when there is a reason beyond green CI or an approval.
- 2026-12-12: Persist through the host's existing state directory and atomic write
  (`Host.StatePath`, `WriteStateFile`) rather than a file in the cache directory, per the
  user pointing out prs already persists board state.
- 2026-12-12: To-dos stay in prs, not in agent-plan. They are short-lived, tied to pull
  requests and deploys rather than a repository's documents, and need to show on the board
  and reach the watcher as events. A to-do about a plan names it in the detail.
- 2026-12-12: Implementation notes from #70. `watcher_todo_done` is the one watcher event
  that wakes the watcher (`isInteresting` in loop.go). To-dos are newest first; ids are `t`
  plus the highest stored number plus one. A failed save leaves the list unchanged and the
  tool returns an error. A to-do without a pull request has no board mark and leaves only
  through `x` or `resolve_todo`.
