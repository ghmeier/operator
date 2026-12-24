---
title: ase and apl by choice, and setup that asks
status: open
tags: [setup, agents]
branch: claude/beautiful-bell-wozoom
created: 2026-12-24
updated: 2026-12-24
---
# ase and apl by choice, and setup that asks

## Context

`plan/2026-12-24-companions-by-choice.md`, completed. It makes `ase` and `apl` a choice, and changes parts of
`plan/2026-12-24-one-setup-for-three-tools.md`, which stays open for the release.

## Done

- operator #110 and #111: `opr --setup` asks what to show and which repositories to use, edits the file in place, and offers
  `ase` and `apl` only when a ticked plugin uses them. See `internal/plugin/setupquestions.go` and `internal/config/edit.go`.
- agent-plan #21 and #22: first docs stay in the clone until `apl init --remote origin`; the pull at session start stops
  after 5 seconds; a store that git did not finish checking out is refused.
- agent-session #20: a session starts without waiting for a mailbox.

## Next steps

- Release when there is a group to release, `apl` first: the released version has no `apl setup`, which `opr --setup` calls.
- Try the Homebrew installation that `opr --setup` offers on a Mac. It was tested only with stand-in programs.

## Gotchas

- `config.Edit` works on single list entries and checks that the result differs in nothing else. It refuses rather than guesses.
- A comment on the line of a plugin that is turned off stays, and can then seem to belong to the next one.
- A session that starts while a Stop hook of `apl` is stuck on a dead remote waits for that hook. Left alone on purpose.
- agent-plan #20 was a much larger version of #21. It was closed because most of it did not need to exist.
