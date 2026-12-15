---
title: Rename to operator
status: active
tags: [rename, release]
created: 2026-12-15
updated: 2026-12-15
next_step: The user merges #74 and then #75 (retarget #75 to main once #74 merges), runs make install and opr once, re-registers the MCP server as opr, and only then tags a release.
---
# Rename to operator

## Goal

The tool is called operator and starts with `opr`. The Watcher plugin and its tab are called
Operator. Someone who used prs runs `opr` once and finds their configuration, events history,
feed state, board cache, and to-dos where they left them, with a notice saying what moved and
what is left for them to do (the Claude Code MCP registration).

## Approach

Decided with the user on 2026-12-15:

- Prose name "operator"; every machine-facing name is `opr`.
- Existing setups are moved once on startup, not read from the old places.
- The GitHub repository becomes ghmeier/operator and the module path follows.
- The watcher plugin is renamed to `operator`, including its configuration table.

### Names, old and new

| What | Old | New |
| --- | --- | --- |
| Binary, Homebrew cask, GoReleaser project | `prs` | `opr` |
| Go module | `github.com/ghmeier/pr-tui` | `github.com/ghmeier/operator` |
| Configuration | `$XDG_CONFIG_HOME/prs/config.toml`, `~/.config/prs/config.toml` | `.../opr/config.toml` |
| Environment variable | `$PRS_CONFIG` | `$OPR_CONFIG` |
| State directory | `$XDG_STATE_HOME/prs`, `~/.local/state/prs` | `.../opr` |
| MCP server name (tools `mcp__opr__…`) | `prs` | `opr` |
| Temporary files, check titles | `prs-edit-*`, `prs-request-*`, `claude mcp prs` | `opr-…` |
| Plugin package | `plugins/watcher`, `plugins/watcher/claude` | `plugins/operator`, `plugins/operator/claude` |
| Plugin, board, table name | `watcher`, `watcher_chat`, `[watcher]` | `operator`, `operator_chat`, `[operator]` |
| Event kinds | `watcher_turn`, `watcher_failed`, `watcher_paused`, `watcher_todo`, `watcher_todo_resolved`, `watcher_todo_done` | `operator_…` |
| To-do state kind | `watcher-todos` | `operator-todos` |
| Watcher's Claude session name and working directory | `prs-watcher`, `<cache>/prs/watcher` | `opr-operator`, `<cache>/opr/operator` |
| Tab title, chat header, notices | Watcher | Operator |

In prose, the product is "operator" in lowercase, and the plugin is "the Operator tab" or "the
operator agent", so a sentence never leaves the reader guessing which one is meant. Agent-facing
text names the MCP server: "the opr tool reply".

Files under `.apl/` are history and are not changed.

### Moving a prs setup

There is a new package `internal/migration` with one exported function:

```go
func MoveFromPrs(configurationPath string, out io.Writer) error
```

`main.go` calls it after `config.ResolvePath` for the interactive start, `--setup`, and `--init`.
It does not run for `--once`, `--version`, or `--reference`, so `--once` stays read-only. That
matters because agents verify with `go run . --config <temporary file> --once` on this machine,
and must not move the user's real directories before the user has installed `opr`.

It does the following, in order. Each step does nothing if its source is missing or its target
already exists, so running it again is harmless:

1. Move the old configuration directory to the new one (`os.Rename`). The old one is the default
   prs directory, worked out the way `ResolvePath` used to work it out, ignoring `--config`.
2. Move the old state directory to the new one.
3. In the new state directory, rename each `<kind>-<hash of the old default configuration path>.json`
   to `<kind>-<hash of the new default configuration path>.json`. These files are the feed state,
   the board cache, and the to-dos, and they are named after a hash of the configuration file's
   absolute path, which step 1 changed. `watcher-todos` becomes `operator-todos` here. The hash
   comes from `internal/plugin`'s `stateFileName`, exported as `plugin.StateFileName` instead of
   copied.
4. Rewrite the configuration file at `configurationPath`, whether or not it was moved, if it
   still uses the old plugin name. This is a line-based text rewrite, so comments and layout
   survive: table headers `[watcher]` and `[watcher.…]` become `[operator…]`, and the quoted
   strings `"watcher"`, `"watcher_chat"`, and `"watcher_…"` become their `operator` forms. These
   strings appear in the `plugins` list, in `ignored_events` entries, and in anything else that
   names the board. The original is kept beside it as `config.toml.before-opr`. Comments that
   mention the watcher are left alone.
5. If `$PRS_CONFIG` is set and `$OPR_CONFIG` is not, say that `PRS_CONFIG` is no longer read.

When anything moved or changed, it writes one notice to `out` (standard error) that lists what
moved where. The notice ends with the Claude Code commands that re-register the MCP server
(`claude mcp remove prs --scope user`, then `claude mcp add --transport http --scope user opr
http://<address>/mcp`) when `[mcp] address` is set. The text stays in the terminal's scrollback
after the board's alternate screen closes. `opr --setup` reports the same registration problem
through its existing check.

A failed move, such as a rename across filesystems, returns an error. The error names both paths
and asks the user to move the directory by hand. `main` stops with that error rather than starting
on a setup that has only half moved.

A configuration file that still has `[watcher]` and is loaded through `--once` gets the strict
loader's unknown-table error. That error gets one extra sentence for this case: `[watcher] is now
[operator]; run opr once to update the file`. This is the only place outside `internal/migration`
that knows the old name.

The old cache directory `<cache>/prs/watcher` is left alone. It is only an empty working
directory, and each run of the agent starts a new conversation.

Past rows in the events database keep the board name `watcher` and the `watcher_…` kinds. They are
history, to-dos are restored from their own file rather than from this history, and rewriting a
live SQLite file is not worth the risk.

### Release and Homebrew

GoReleaser publishes an `opr` cask to `ghmeier/homebrew-tap`. The old `prs` cask stays in the tap
until the user removes it. The README says to run `brew uninstall --cask prs` and then
`brew install --cask ghmeier/tap/opr`.

The user renames the repository on GitHub (`gh repo rename operator`), because it is outward-facing.
GitHub redirects the old URL, so the order relative to the branches does not matter for building.

## Steps

1. **Rename** (branch `rename-to-operator`, from `main`). Done: pull request #74, head 4921283. This is everything in the table above,
   and nothing else. `git mv` the module path and the `plugins/watcher` packages, then update
   imports, identifiers (`watcherPlugin` becomes `operatorPlugin`, and so on), the starter
   configuration, README, `docs/writing-a-plugin.md`, CLAUDE.md, `.claude/` agent and skill
   descriptions, `.gitignore` (`/opr`, `/operator`), the Makefile, and `.goreleaser.yaml`. Tests
   follow the new names, and no tests are added.
   Verify: `go vet ./... && gofmt -l . && go test -race ./...`. Then
   `go run . --config <temporary file using plugins = ["operator"] and [operator]> --once`.
   `grep -rIn -E '\bprs\b|PRS_|pr-tui|[Ww]atcher'` outside `.apl/` and `.git/` lists only
   deliberate leftovers, each explained in the report.
2. **Move a prs setup on startup** (branch `move-prs-setup`, from step 1's branch). Done: pull request #75, head 327c213. This adds
   `internal/migration`, exports `plugin.StateFileName`, adds the call in `main.go`, and adds the
   hint on the unknown `[watcher]` table error.
   Tests use temporary `HOME`, `XDG_CONFIG_HOME`, and `XDG_STATE_HOME`:
   - a full prs setup moves, and its state files take the new hash;
   - the configuration rewrite turns a realistic file into one that `config.Load` accepts, and
     leaves the backup;
   - nothing changes when the new directories already exist (one table-driven test covering
     both directories);
   - the notice includes the MCP commands only when `[mcp] address` is set.
   - `main` does not move anything under `--once`.
   Verify as in step 1. Then, against a copy of a prs setup in a temporary `HOME`, run `go run .
   --setup` and check the moved tree and the notice. Do not run it against the real home
   directory; the user does that by installing.

Both land before the next release tag, because step 1 alone strands an existing prs setup.

## Risks

- **A prs process still running during the move.** Its open files follow the directory it
  already has open, but later writes by path recreate `~/.local/state/prs`. The notice asks the
  user to quit any running prs first. Nothing detects it.
- **The configuration rewrite misses an unusual form**, such as a single-quoted `'watcher'`. The
  strict loader then reports the exact key, and the backup is there. The rewrite handles both TOML
  quote styles.
- **The size of step 1's diff.** It is mechanical, but it touches about 250 files. The reviewer
  should read the diff with renames detected, and read every line that is not an import path or a
  test-only change.

## Notes and decisions

- 2026-12-15: The user chose `opr` for every machine-facing name, a move on startup, renaming the
  repository and module, and renaming the watcher plugin to `operator`, including its table.
- 2026-12-15: Step 1 landed as pull request #74. The implementer used `opr` in agent-facing text and for the
  running process ("This session was started by opr", "A running opr may hold it"), and used "operator" in
  descriptive prose. The plugin's labels are "Operator" for the tab, chat header, and notices,
  "the operator agent" in sentences, and `message operator` and `operator to-dos` as action labels. The project
  lead reworded the opening of CLAUDE.md so that it names the product instead of repeating the command.
- 2026-12-15: The GitHub repository is already ghmeier/operator, and the local remote points there.
- 2026-12-15: Step 2 opened as pull request #75, against rename-to-operator. A run against a copy of the
  real setup in a temporary home directory moved both directories, rewrote exactly the plugins entry and the
  table header, and renamed the state files once they carried that home's hash. Code review found that
  when the new directory already exists (for example, one that `opr --once` created), the move skipped
  quietly and left the history and to-dos behind. The decision is to merge the entries when no name
  collides, and otherwise to stop with an error naming the collisions, moving nothing. The review also
  narrowed the configuration rewrite to the plugin's own names, refused a configuration path inside the
  old directory, and printed the full notice only when something moved. These changes were sent back to
  the implementer.
- 2026-12-15: The review fixes landed in 327c213. The project lead verified the branch with `go vet`, `gofmt`, and
  `go test -race ./...`, then ran it against a copy of the real setup in a temporary home directory. Both
  directories moved, three state files took the new hash, two configuration lines changed, `--once` moved
  nothing beforehand, and a second run printed nothing. When a configuration directory and a state directory
  collide, the configuration directory has already moved by the time the state collision stops the run. A rerun
  after a manual merge finishes the remaining steps.
- 2026-12-15: Left alone: the old cache directory `<cache>/prs/watcher`, past events in the database
  that keep the board name `watcher`, and the `prs` cask in the Homebrew tap.
