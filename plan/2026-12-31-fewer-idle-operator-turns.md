---
title: Fewer idle operator turns
status: active
tags: [operator] last_pr: 136 next_step: Merge 135 and 136, then release and compare turns per hour
created: 2026-12-31
updated: 2026-12-31
---

# Implementation Plan: Fewer idle operator turns

## Goal

The operator spends no turn on routine workflow runs, and its prompt shows recent turns that say something. Long, busy
days cost fewer tokens, and the operator still hears about everything that needs it.

## Why

This continues [fresh operator turns](2026-12-30-operator-fresh-turns.md), which cut the first real turn to about 15,400
tokens from an average of about 330,000. What remains is mostly a fixed cost per turn, so the next saving is fewer turns.

Measured on the operator's conversation from 2026-12-28 to 2026-12-31, 1,542 turns:

- 792 turns called no tool. 690 of those replied "Nothing to do"; the other 102 told the user something.
- 439 turns were started by workflow runs alone, and 345 of them called no tool.
- 213 turns (14%) were started only by routine runs as defined below, and 208 of them called no tool. In the other 5,
  the run was not something that had to be handled at once.
- The prompt lists the last 5 turns. On 2026-12-31 at 06:24 all 5 were "Nothing to do", and the useful turns before
  them were left out.

## Approach

### Idle turns are left out of the latest turns

- A turn is idle when it finished, the user did not start it, it called no tools, and its reply starts with "Nothing to
  do", which the fixed instructions prescribe. Both conditions are needed, because 102 turns without a tool call told
  the user something.
- Idle turns are skipped wherever the prompt lists history: "Your latest turns" and the histories of pull requests and
  sessions, where they would otherwise take one of the limited places. Each search asks for 50 more events than it
  needs, to make up for the ones it skips. Failed turns are never idle. The conversation with the user is unchanged.
- An idle turn still counts as a finished turn wherever the code asks whether a later turn finished.
- Idle turns stay in the event history and on the Operator board.

### Routine events wait for the next turn

- `plugin.Event` gains `Routine bool`: worth knowing, but not worth acting on by itself. The plugin that publishes an
  event sets it, so the operator does not need to know about workflows. It is not saved in the events database.
- The workflows plugin sets it on a run that started, unless a person started it by hand, and on a run that succeeded
  when a schedule or a pull request triggered it. The pull request board already reports `ci_passed`. Failed and
  cancelled runs, and successes of deploys, merge queue runs and runs started by hand, are not routine.
- The operator queues a routine event as it does now, but it does not start a turn or extend the quiet period. The next
  turn that something else starts lists it. When the queue is full, routine events are dropped first.
- There is no new setting. `ignored_events` still removes an event entirely.

## PRs

The two are independent and can run at the same time.

### PR 1: Leave idle turns out of the prompt
- **Branch:** `skip-idle-turns` (from `main`)
- **Scope:** "Idle turns are left out of the latest turns".
- **Key files:** `plugins/operator/recall.go`, `plugins/operator/turn.go`
- **Follow:** `historyReader.newest` and `historyReader.limitFor`, which every history list goes through
- **Tests:** After one turn that acted and six idle ones, the prompt lists the one that acted and none of the idle ones. A
  turn without tool calls that told the user something is listed.
- **Done when:** A prompt built from a copy of the real events database lists five turns that say something.

### PR 2: Let routine events wait
- **Branch:** `routine-events-wait` (from `main`)
- **Scope:** "Routine events wait for the next turn".
- **Key files:** `internal/plugin/events.go`, `plugins/workflows/events.go`, `plugins/operator/loop.go`,
  `docs/writing-a-plugin.md`
- **Follow:** `readyToWorkLocked`, `receive` and `awaitQuiet` in the loop
- **Tests:** A routine event alone starts no turn, and the next turn lists it. One table for which runs are routine, by
  trigger and status.
- **Done when:** A started pull request run wakes nothing, and a failed one still does.

## Checks on the running version

- Settled: fresh turns share the prompt cache. The second turn read 9,039 tokens of instructions and tool definitions
  from it and wrote 5,440 in its first model call. The cache lasts an hour.
- After a busy day, compare tokens per turn, turns per hour, and repeated or missed messages to sessions.

## Risks

- **A hold that waits for a scheduled job.** Its success no longer starts a turn, so the operator hears of it with the
  next one. On a quiet night that can be hours. Failures still start a turn at once.

## Review Patterns

- An idle turn is still a finished turn: leaving it out must not make an answered request look open.
