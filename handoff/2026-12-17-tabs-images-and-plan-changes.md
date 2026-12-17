---
title: Tabs from screens, images, smaller binary, and a plan's changes in one view
status: open
tags: [host, agent-plans]
branch: main
created: 2026-12-17
updated: 2026-12-17
---
# Tabs from screens, images, smaller binary, and a plan's changes in one view

## Context

Continues `plan/2026-12-17-tabs-filters-images-and-size.md` and `plan/2026-12-17-plans-and-their-pull-requests.md`. Both are completed. The work was reviewed and fast-forwarded into local `main` without pull requests, as the user asked.

## Done

- The tab bar stays visible around open screens, each tab keeps its own screens, and the digits 1 to 9 go to a tab (`internal/plugin/model.go`, `view.go`).
- Filters are remembered for each configuration file (`internal/plugin/filterstate.go`).
- Images are drawn in descriptions, comments, and documents in kitty-compatible terminals (`internal/images`, setting `images`).
- Release builds and `make install` use a patched copy of glamour (`scripts/prepare-glamour.sh`): 21.4 MB in place of 24.6 MB on macOS arm64.
- The plans board lists each document's real pull requests (`plugins/agentplans/documentpullrequests.go`).
- `P` on a pull request opens its linked document (`Selection.On` and `Selection.Open` in the host).
- `d` on a plan shows the files of all its pull requests, and of linked branches without one, in one view (`plugins/pullrequests/changesetscreen.go`, `plugins/agentplans/branchdiff.go`). The host's openers (`internal/plugin/openers.go`) keep the two plugins apart.

## In progress

Nothing.

## Next steps

- Push `main` when the user asks. It was 20 commits ahead of `origin/main` when this was written, and GitHub's CI has not run on any of them, including the new build step for the glamour patch.
- The merged worktrees of this work can be removed.

## Gotchas

- `P` works from the pull request board only. The diff and description screens offer a fixed list of the pull request plugin's own actions.
- An image that fails to load is not tried again until operator restarts.
- `d` needs the `pull_requests` plugin to be on, and the `Pull requests` column to have loaded.
- A branch that was fast-forwarded can be shown only on the machine that merged it, while git keeps the reflog.
- When a glamour upgrade makes `scripts/glamour.patch` fail, update the patch against the new version.
- A screen that is not on its own board's tab must run effects through its own selection, or its notices appear on a board nobody is looking at.
