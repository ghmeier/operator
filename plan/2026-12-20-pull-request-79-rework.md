---
title: "Rework of pull request 79: board customization and external agents"
status: completed
tags: [pullrequests, agents]
created: 2026-12-20
updated: 2026-12-20
next_step: Steps 7 to 9 wait for the Codex plan (agent sessions providers). Then the external provider joins as one of several.
---
# Rework of pull request 79: board customization and external agents

## Goal

Land what is worth keeping from Anna Xing's pull request #79 as a series of fresh branches off `main`,
reshaped to fit the host and provider design. Afterwards a user can:

- see one mark, from GitHub's own merge state, for a pull request that can merge;
- choose which columns and filters every board shows, and in what order, in that board's own table;
- read a help line that fits the terminal without a setting;
- connect sessions and documents from an agent other than Claude Code and apl through a program of their own.

Pull request #79 is closed with a comment that links the replacement pull requests once they are open.

## Approach

### Kept from #79 as it is

Cherry-picked so Anna stays the author: the conflict that stays while GitHub rechecks it, `[github] search`,
`[github] ignored_statuses`, stacked pull requests nested under their base (`Column.Parents`), the State
column kept whole in a narrow window (`MinWidth`, `NeverCut`), and `x` to close a pull request, without its
`Pending: true`.

### Dropped from #79

- Faint rows while a merge runs (`Effect.Pending`, `Board.Pending`): ♻️ already marks the merge queue.
- `hidden_help`: replaced by a help line that fits.
- `hidden_columns` and `hidden_filters`: replaced by the `columns` and `filters` lists.
- `ReadyToMerge` and its retried per-pull-request query: replaced by the merge state.
- `internal/origin`: the remote parsing stays in `plugins/agentplans/github`.

### Merge state

`mergeStateStatus` joins `pullRequestNodeFields`, so the board's one query brings it; `mergeable` leaves the
query. A read-only query confirmed it needs no preview header. The GitHub provider maps it to a neutral
`pullrequests.MergeState`: ready (CLEAN, HAS_HOOKS, UNSTABLE), conflicting (DIRTY), behind (BEHIND),
blocked (BLOCKED), draft (DRAFT), unknown. UNKNOWN keeps the last known state for that pull request, which
generalizes the conflict cache from #79; there is no retry, since asking is what makes GitHub work it out
and the next refresh reads the answer. `HasConflicts` becomes a method on the merge state.

State column marks: 🚢 alone when ready, in place of ✅ and 🟢; 💥 when conflicting; ⏫ when behind; nothing
new when blocked, since ✋, ❌, or 🔴 say why. 📝, ✋, ♻️, ⏩, and the CI marks stay, and CI events are
unchanged. Readiness no longer depends on the base being the default branch.

### Columns and filters per board

Each board's own table, or its section for workflows, takes two optional keys:

```toml
[pull_requests]
columns = ["#", "Title", "State", "Plan", "Review requested", "Updated"]
filters = ["Repositories", "Labels"]

[[workflows.sections]]
title = "Deploys"
columns = ["Workflow", "Status", "Started"]
```

- `columns` sets which columns are drawn and in what order. Unset draws every column.
- `filters` sets which filters the line above the board shows. The `f` menu keeps all of them.
- The host exports a small settings struct with both keys that plugins embed in their section struct, and
  `plugin.Board` gets `ShownColumns` and `ShownFilters`. The operator plugin's keys apply to its todos
  board, since its chat board has no columns.
- The host checks the names after every plugin's `Setup`, so columns other plugins add, such as Plan, are
  valid, and an unknown name is an error that names the table, the key, and the columns there are.
- A column that is not shown loads nothing. A `Within` column follows the column it is drawn in.

### Help line

When the help line is wider than the terminal, the host drops the board's or screen's own keys from the end
until it fits. `r refresh`, the tab keys, and `q quit` or `esc back` always stay.

### Keys that arrive together

Kept from #79, but the host splits a burst for any board or screen that is not `Typing`, so every screen
gets the fix and `plugin.KeysTypedTogether` and the pull request plugin's `updateWithEachKey` go away.

### Agent sessions

`[agent_sessions] provider = "external"` with `command`, as in #79, plus its smaller additions: `mark`, the
⚡ and ❗ marks, the open-session action, reply events, and document references that carry a repository.
The chat screen (`chat = true`, `shell.Stream`) lands on its own branch after it.

### Agent plans

`plugins/agentplans` gets a documents `Provider` interface, in place of #79's `command` that swaps the apl
program. The `apl` provider is the default and holds what #79's `source` struct held; an `external`
provider runs `[agent_plans] command`. The `Pinned`, `Author`, and `Path` fields stay on `Doc`. The existing
`provider` key names the logins provider, so the documents provider is chosen by a new key, `documents`,
with default `"apl"`.

### CLAUDE.md

Cut what restates the code, the README, the plugin guide, or a rubric that a judge or test already enforces.
Keep only rules and facts a reader could not get elsewhere.

- Remove the architecture tree.
- Replace the contribution table with a pointer to `docs/writing-a-plugin.md`. Keep the paragraphs on where
  plugin code runs and on adding to another plugin's board, which are rules.
- Remove the note on keeping the guide in step with `plugins/tickets`; `guide_test.go` fails when they differ.
- Remove the paragraph on where the configuration file lives, which the README has. Keep the configuration rules.
- State the boundary generally: only a provider package runs the command-line tool of the service it wraps
  (`gh`, `claude`). Fix the same list in `.claude/agents/refactorer.md`, which names only one package.
- Cut the general test rules that the test judge's rubric enforces. Keep what is particular to this
  repository: which layer tests what, `plugintest` and `configtest`, replacing `shell.Run`, and no network.
- Leave out #79's table of agent sources; it belongs in the README.

## Steps

Each step is one branch off `main`, opened as its own pull request. Steps 2 to 6 touch the pull request
board and the host table, so they run in order.

1. Done in #80. `claude-md-cleanup`: the CLAUDE.md and refactorer changes above. Verify by reading.
2. Opened as #81. `merge-state`: first because GitHub's behavior is the least certain part. Verify with provider tests on
   canned responses for each state and UNKNOWN after a known state, a host-driven test of the marks, and a
   `--once` run against real repositories.
3. `pull-request-board-fixes`: cherry-pick the kept commits from #79 and resolve them against step 2.
   Verify with `go test ./...` and a `--once` run in a narrow and a wide terminal.
4. `board-columns-and-filters`: the host change and the keys on every board-owning plugin, the starter file,
   the README, and the plugin guide with `plugins/tickets`. Verify with host tests for order, unknown names,
   contributed columns, and skipped loads, and a `--once` run.
5. `help-line-fits`: verify with a host test at a narrow width.
6. `keys-typed-together`: verify with a host test on a board and on a screen, and one on a `Typing` screen.
7. `agent-sessions-external`: the external provider, the smaller additions, and the session half of the
   connecting-an-agent guide and its example. Verify with provider tests that replace `shell.Run`, and a run
   with the example program.
8. `agent-sessions-chat`: the chat screen and `shell.Stream`. Verify with the example program's `watch`.
9. `agent-plans-documents-provider`: the interface, the `apl` and `external` providers, and the documents
   half of the guide. Verify that the default configuration behaves exactly as before with a `--once` run,
   and the external provider with the example program.

## Risks

- GitHub may answer UNKNOWN for longer than one refresh on a busy repository. Step 2 measures how many
  refreshes it takes on real repositories before the marks are finished.
- Validating column names after every `Setup` adds an ordering rule to the host. Step 4 covers a column from
  another plugin and a plugin that is switched off.
- Cherry-picks from #79 were written against code that steps 2 and 4 change. Step 3 runs after step 2, and
  drops the guide's mention of `Hidden` that the narrow-window commit carries from the left-out hiding commit.
