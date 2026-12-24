---
title: Shared repositories and every error at once
status: closed
tags: []
branch: claude/gallant-mendel-vgcasc
created: 2026-12-24
updated: 2026-12-24
---

# Shared repositories and every error at once

Summary of `plan/2026-12-24-simpler-configuration.md`, all merged to `main` and not yet released.

- `repositories` and `clone_root` at the top of the file serve pull requests, workflows, GitHub issues, and agent plans. A
  plugin's own setting replaces them (pull requests 105 and 107).
- `opr` and `opr --setup` name one mistake of every plugin in a run (106).
- A session source that fails no longer hides the others or leaves stale marks, and `--setup` checks `ase` (103).

## Next steps

- Run `opr --once` on a machine with full GitHub access: the pull request and requests boards were not checked with real data.
- Continue with `plan/2026-12-24-one-setup-for-three-tools.md`, which waits for approval.

## Gotchas

- A board's `Load` that fails altogether must return nil rows. Empty rows with an error mean "answered, and there are none".
- `repositories` written under `[github]` or `[workflows]` by mistake is that table's own list, without a warning.
- While a local provider fails, marks use its remembered branch and status even when `ase` has newer ones.
