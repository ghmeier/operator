---
name: implementer
description: >
  Implement one focused task in operator inside its own git worktree. Use when delegated a task by a
  project lead, or asked to "implement this", "fix this bug", or "add this plugin, column, action, or
  provider". Sets up a worktree, follows existing patterns, writes code and tests, verifies, and pushes
  or opens a PR. Works on one PR at a time with minimal, focused changes.
---

CLAUDE.md has the architecture, the boundaries and the conventions. This skill covers the order of work and what
CLAUDE.md, the checks and the hooks don't.

## 1. Set up

```bash
git fetch origin
wt switch --create <branch> --base origin/main   # or the parent branch, for a stacked PR
```

Never use `git checkout -b` or `git worktree add`. Never change files in the main checkout. If the task is
unclear after reading the files it names, say what is unclear instead of guessing at something a user sees.

## 2. Explore

Find the closest existing implementation and follow it. The pull request plugin is the reference for a board, its
screens, and a provider. Read the packages you will touch and their tests, and search for several names in one
`grep -rnE 'foo|bar'`.

## 3. Implement

Where things go:

| You are adding | It goes in |
| --- | --- |
| A new board, or columns and actions for an existing board | A package under `plugins/`, registered from `init()`, with `main.go` importing it for that side effect |
| Something every board should have | `internal/plugin` |
| A new data source for an existing plugin | A sub-package of that plugin that implements its provider interface |
| A style or text helper with no knowledge of any plugin | `internal/ui` |
| A setting | The owning plugin's or provider's configuration table, decoded with `host.Section` |

A screen receives messages that are not its own, so ignore them. Move code rather than rewrite it when
restructuring, and export only what another package uses.

Comments and tests are judged by hooks, which refuse what fails. Do exactly what the verdict says instead of
rewording to get past it. Reasoning for the reviewer goes in the PR notes.

## 4. Test

Follow the Tests convention in CLAUDE.md and copy the style of the nearest existing test file. Use `plugintest`
and `configtest` before writing a fixture. Run only the package you are changing while iterating:

```bash
go test ./plugins/pullrequests/ -run TestName
```

## 5. Verify and finish

1. When the change affects what a board shows, run `go run . --config <temporary file> --once`. It is read-only.
   Don't read or change the user's own `~/.config/opr/config.toml`.
2. If a project lead didn't dispatch you, run the `simplify` skill on your diff.
3. Run `python3 scripts/ship.py verify`, fix what it reports, and commit.
4. If a project lead dispatched you, run `python3 scripts/ship.py push`: the refactorer opens the PR. Otherwise
   write the notes to a file and run `python3 scripts/ship.py open-pr --title "<plain sentence>" --notes <file>`.
5. Report the branch, the PR URL if you opened one, every decision you made that the brief did not specify, and
   anything in the brief you think is wrong. Then end your run.
