---
title: Rename to operator
status: open
tags: [rename, release]
branch: move-prs-setup
created: 2026-12-15
updated: 2026-12-15
---
# Rename to operator

Plan: `.apl/plan/2026-12-15-rename-to-operator.md`.

## Context

The tool is now called operator, and the command is `opr`. Every name a machine reads uses `opr`: the
configuration directory, the state directory, `$OPR_CONFIG`, the MCP server, and the Homebrew cask. The
watcher plugin is now the operator plugin. That covers its package, its `[operator]` table, its boards,
its event kinds, and the Operator tab. The GitHub repository is ghmeier/operator, and the module path is
`github.com/ghmeier/operator`.

## Done

- Pull request #74 (`rename-to-operator`, from `main`) is the mechanical rename.
- Pull request #75 (`move-prs-setup`, against `rename-to-operator`) moves an existing prs setup on the first
  run of `opr`. The code is in `internal/migration/migration.go` and is called from `main.go` whenever
  `--once` is not set. It moves or merges the configuration and state directories, and renames the state
  files whose names hash the configuration path (`watcher-todos` becomes `operator-todos`). It rewrites the
  plugin's names in the configuration file, keeping a `.before-opr` backup, and prints a notice that ends
  with the `claude mcp` commands. `config.RenamedPluginHint` adds a hint to the loader's errors for a
  leftover `watcher`.

## Next steps

1. Merge #74. Retarget #75 to `main`, then merge it.
2. Run `make install`, quit any running `prs`, and run `opr` once. Follow the notice to re-register the MCP
   server: `claude mcp remove prs --scope user`, then `claude mcp add ... opr ...`.
3. Tag the next release only after both pull requests are merged. #74 on its own leaves a prs setup
   unread.
4. Optionally remove the `prs` cask from ghmeier/homebrew-tap.

## Gotchas

- State files are named `<kind>-<hash of the configuration file's absolute path>.json`. Anything that
  moves the configuration file has to rename them, or the user loses their to-dos and feed catch-up.
- When you test the move on a copy of a real setup in a temporary home, rename the copied state files to
  that home's hash first. Otherwise they keep the real home's hash, and the move skips them.
- `--once` must never call the move. Agents verify with `--once` on the user's machine.
- With `HOME` replaced, `go run` puts its build cache in the fake home. Build to a temporary directory
  with `-o`, and pass the real `GOCACHE`.
- When both an old and a new directory exist, the move merges them only if no entry names collide.
  Otherwise it moves nothing in that directory and stops with an error. The configuration directory moves
  first, so a state collision can stop the run after the configuration directory has already moved. A
  rerun after a manual merge finishes the rest.
- Past rows in the events database keep the board name `watcher`.
