---
title: Watcher to-dos replace suggestions
status: closed
tags: [watcher]
created: 2026-12-12
updated: 2026-12-17
---
# Watcher to-dos replace suggestions

Plan: `.apl/plan/2026-12-12-watcher-todos.md`. Merged as #70.

## What was built

The watcher's `suggest` tool and Suggestions pane are gone. The watcher now raises to-dos
for things only the user can do or decide with `add_todo` (title, markdown detail, optional
pull request, optional id to update) and closes them with `resolve_todo`. The Watcher tab's
To-dos pane shows them: `enter` opens the detail, `x` marks one done, and `C` messages the
watcher about it. The pull request board shows `☐` on rows with an open to-do, and `w` opens them.
Open to-dos are listed in every turn's prompt so the watcher can update or resolve them.

## Key files

- `plugins/watcher/todos.go`: the to-do book, both tools, the column, and the `w` action.
- `plugins/watcher/board.go`: the To-dos pane.
- `plugins/watcher/prompt.go`: the instructions about to-dos and the open list in the prompt.
- `internal/plugin/feedstate.go`: `Host.StatePath(kind)` and `WriteStateFile`, so plugins
  save state next to the host's feed and board state, keyed by the configuration path.

## Gotchas

- `watcher_todo_done` is the only watcher event that wakes the watcher (`isInteresting` in
  `loop.go`); `watcher_todo` and `watcher_todo_resolved` do not.
- Nothing clears a to-do automatically when its pull request changes or merges. Only `x`
  or `resolve_todo` remove one.
- Watcher tests set `XDG_STATE_HOME` to a temporary directory so they never touch real state.

## Next steps

- After about a week, read the watcher transcripts in
  `~/.claude/projects/-Users-ghmeier-Library-Caches-prs-watcher/` and check whether it
  over-raises to-dos, duplicates them, or leaves stale ones. If stale ones pile up, resolve
  a to-do when its pull request leaves the board.
