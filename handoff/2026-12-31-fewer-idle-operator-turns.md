---
title: Fewer idle operator turns
status: open
tags: [operator]
branch: main
created: 2026-12-31
updated: 2026-12-31
---

# Fewer idle operator turns

## Context

This continues the [fresh operator turns handoff](2026-12-30-operator-fresh-turns.md) and replaces its next steps. Fresh
turns made each turn small; this change runs fewer of them and keeps idle ones out of the prompt. The design is in
[the plan](../plan/2026-12-31-fewer-idle-operator-turns.md).

## Done

- #135: a turn that called no tools, was not started by the user, and replied "Nothing to do" is skipped in the prompt's
  history lists. The check is `isIdle` in `plugins/operator/turn.go`, used by `historyReader.newest` in `recall.go`.
- #136: `plugin.Event` has `Routine`. The operator queues a routine event without starting a turn for it (`loop.go`).
  `isRoutine` in `plugins/workflows/events.go` decides which runs are routine.
- opr was restarted on 2026-12-31 at 06:24 with #132 to #134. The operator saved its holds as its own to-dos t7 to t14.

## In progress

Nothing is released since 0.15.1. The running opr is a local build of aa73f7c, without #135 and #136.

## Next steps

1. Do not release yet. The user wants to test #132 to #136 on a local build first, because they change how the operator
   works. Run `make install` on `main` and restart opr.
2. After a busy day, compare with the old conversation (1,542 turns from 2026-12-28 to 2026-12-31): about 330,000 tokens
   read per turn, 792 turns without a tool call, 213 started only by routine runs. The `operator_turn` events hold the
   numbers; `search_events` returns them with `include_data`.
3. Look for repeated or missed messages to sessions, questions a session leaves only in its own window, and to-dos the
   operator saves for itself and does not resolve. The plan's notes have three benchmarks from replayed turns that
   point to these.
4. Release when the user is satisfied with the test. To-do t5 on the Operator board tracks it.

## Gotchas

- An idle turn is still a finished turn. Skipping it where the code asks whether a request was answered would make the
  request look open again.
- Routine events wait in memory only. Those waiting when opr quits are not listed in a later turn, but the event history
  keeps them.
- The operator hears of a successful scheduled run with its next turn, which can be hours later on a quiet night.
- The prompt cache is shared between fresh turns and lasts an hour, so the first turn after a quiet hour writes it again.
- `ase send <to> -` sends a dash. To send text from standard input, leave the message out.
