---
title: Start every operator turn fresh
status: active
tags: [operator]
created: 2026-12-31
updated: 2026-12-31
last_pr: 134
next_step: Fix the review findings on operator-fresh-turns, then release 132, 133 and it together
---

# Implementation Plan: Start every operator turn fresh

## Goal

The operator agent starts each turn in a new conversation. What it needs to remember is kept by opr, on disk, and
given to it in the prompt or through search. Each turn costs a fraction of what it does now, nothing is lost to
compaction, and every turn leaves a record that can be reviewed afterwards.

## Why

Measured on the operator's conversation from 2026-12-28 to 2026-12-30:

- The conversation compacts at about 367k tokens. An average turn re-reads about 330k tokens over 1.65 model calls.
  A fresh conversation starts at about 10k.
- Of 679 turns that acted, 477 made no lookup first. They relied on the conversation and the event prompt.
- Messages sent to sessions, what the user tells the operator, the detail of to-dos, and started sessions are not saved
  as events. Holds and promised follow-ups exist only in the conversation and its compaction summary.
- Waiting for the first output is only slightly slower with a full context (1.7 against 1.5 seconds), so the gain is
  tokens and reliability, not speed.

## Approach

### What is recorded

- `plugin.Event` gains `Data json.RawMessage`, saved in a new `data` column of the events database through
  `addedColumns`. `search_events` leaves it out unless `include_data` is true.
- `agent_sessions` publishes `session_message` for every message that is delivered, from the one place all of them
  pass through (`combinedProvider.Send`), and `session_started` from `sessionStarter.start`. The row key is the
  session's row key where it is known, the detail is the full text, and the actor says whether a person sent it from
  a board or it came through a tool. `session_reply` gets the session's row key too.
- The operator publishes `operator_message` for what the user tells it, and saves the detail of a to-do with its event.
- `operator_turn` and `operator_failed` carry data: the events and messages that started the turn, every tool call with
  its input and whether it failed, the provider and model, tokens read, written and produced, duration, and the
  conversation ID, which leads to the full transcript.
- None of the new kinds can start a turn. This is fixed in `isInteresting`, not left to `ignored_events`, because a
  turn started by the operator's own message would repeat forever.

### To-dos hold what the operator must remember

A hold ("do not enable auto-merge on X until Y") or a promise ("when X is live, start Y once") is a to-do. To-dos are
already saved, listed in every prompt, and shown on the Operator board, where the user can mark one done.

- `add_todo` gains an optional `assignee`: `user` (the default), `operator`, or the ID of a live session as
  `list_sessions` reports it. An unknown session is refused. There are no new tools and no second list. A to-do saved
  by an earlier version belongs to the user.
- A to-do for a session records what the operator is waiting for that session to do. Assigning one sends nothing: the
  operator still tells the session with `message_session`, so that every message to a session goes one way.
- The session's name is saved with its ID, so the board can still name it after the session ends. The prompt says when
  an assigned session is no longer live, so that the operator can reassign or resolve the to-do.
- The board gets an Assignee column showing `you`, `operator`, or the session's name, and lists the user's to-dos first.
  The to-do mark on the pull request board stays for the user's to-dos only.
- The prompt gives each open to-do's detail as well as its title, because a title alone does not say what to wait for.
- The instructions and the tool descriptions, which now say a to-do is only for the person, say who to assign one
  to and to resolve it once it is done.

### What the prompt of a fresh turn contains

In this order: the time, open to-dos in full, live sessions, the recent conversation with the user, the operator's last
turns, the state and history of what this turn is about, and last the events or messages that started it.

- Live sessions: one line each with ID, name, status, whether it is limited, repository, branch, and what it works on.
- Conversation: the last 10 turns the user started, with their messages and the replies, from the last 3 days. A turn
  the user started is saved with the actor `you`, so that it can be found.
- Last turns: 5, with their replies. A failed one says what had started it, so that its events are not lost.
- Pull requests of this turn: those of its events, and those its messages name by URL or by a number that only one row on
  the board has. At most 10. Each gets the fields `list_pull_requests` reports and its last 15 events: its own, and
  those of the sessions and operator boards that name it. `#79` does not match `#790`.
- Sessions of this turn: those in its events and those working on its pull requests, each with its last 8 events.
- Messages to sessions, sessions started, and the user's messages do not count towards the 15 or the 8: the newest 10
  of them are always listed. Each says who sent it. Whenever a limit is reached, the prompt says that older events exist.
- A past request and its answer are kept or dropped together. The conversation lists finished turns only.
- A user message is unfinished until a finished turn has it. It is carried into the next turn after a failure or after opr
  quit, with a warning that part of it may already be done, and with the state and history of what it names.
- A failed turn lists the actions it took before it failed. Its events are listed in full until a finished turn follows.
  Failed turns share their own limit of 40,000 characters.
- Reading rows gives up after 10 seconds, and the prompt then says that the state is unknown.
- No event is listed twice. Long details are shortened, and history as a whole is limited to 40,000 characters, dropping
  the oldest first. The prompt says when something was left out and that `search_events` has it.
- When the history cannot be read, the turn still runs and the prompt says so.

A continuing conversation gets the prompt it gets now, with to-do titles and assignees only: anything more would be
repeated in its context at every turn.

Two host methods, each used by this change:

- `host.ProvideEventHistory(search)` and `host.SearchEvents(query)`: the `events` plugin offers its search, and the operator
  uses it. Every field of the query narrows it: boards, row keys, mentions, kinds, actors, a time range, and a limit.
- `host.ReadRows(ctx, boardName)`: rows with their cells, read on the update loop for a caller on a background goroutine,
  through the same path as a tool call. It tells a board that has not loaded from an empty one.

### Fresh turns

- Fresh turns are on when the `events` plugin is on, and there is no setting for it. Without `events` there is no
  history to look back on, so the operator keeps one continuing conversation, as it does now.
- `ProviderSettings` gains `StartFresh bool`. When it is true, `Wake` starts a new conversation every time and neither
  reads nor writes the saved ID, and `fallbackProvider` adds no handoff text. When it is false, resuming, the saved ID,
  and the handoff text work as they do now.
- Transcripts are still saved, so that a turn can be reviewed.
- With fresh turns, the fixed instructions say that nothing is remembered between turns, that a hold or promise must be
  saved as a to-do before the turn ends, and that `search_events` has older history.

## PRs

These run in sequence, because all of them change `plugins/operator`.

### PR 1: Record messages and turns
- **Branch:** `record-operator-history` (from `main`)
- **Scope:** Everything under "What is recorded".
- **Key files:** `internal/plugin/events.go`, `plugins/events/store.go`, `plugins/events/tools.go`,
  `plugins/agentsessions/provider.go`, `plugins/agentsessions/start.go`, `plugins/operator/loop.go`,
  `plugins/operator/provider.go`, both provider packages
- **Follow:** `addedColumns` for the database column, `todoEvent` for publishing.
- **Tests:** A delivered message is recorded once and a failed one is not. The new kinds do not start a turn. A database
  made by an earlier version gains the column. Token use is parsed from canned output of each provider.
- **Done when:** A message sent from a board and one sent by a tool are both found by `search_events`.

### PR 2: To-do assignees
- **Branch:** `todo-assignees` (from `record-operator-history`), PR 133
- **Scope:** Everything under "To-dos hold what the operator must remember".
- **Key files:** `plugins/operator/todos.go`, `plugins/operator/board.go`, `plugins/operator/prompt.go`
- **Tests:** An assignee survives a restart, and a to-do saved without one belongs to the user. An unknown session
  is refused. The prompt says when an assigned session has ended, and includes the detail of open to-dos.
- **Done when:** A to-do for each kind of assignee shows on the board under the right name and in full in the next prompt.

### PR 3: Start every turn fresh
- **Branch:** `operator-fresh-turns` (from `todo-assignees`), PR 134
- **Scope:** Everything under "What the prompt of a fresh turn contains" and "Fresh turns", in one change, because the
  added context is only right for a fresh turn, and a fresh turn needs it.
- **Key files:** `internal/plugin/host.go`, `internal/plugin/tools.go`, `plugins/events/store.go`,
  `plugins/operator/prompt.go`, `plugins/operator/loop.go`, `plugins/operator/fallback.go`, both provider packages
- **Tests:** The second turn's command line has no resume argument when `events` is on, and has one when it is off. The
  prompt includes a message sent earlier to the pull request's session. `#79` does not bring in `#790`. History over the
  limit drops the oldest and says so. `ReadRows` returns when opr shuts down.
- **Done when:** Prompts built from a copy of the real events database look right for ten recent turns.

## Switching over

A hard cutover: the user releases and restarts, and the old conversation is left behind without copying anything from it.
After a day, compare tokens per turn from the turn records with the figures above, and look for repeated or missed
messages to sessions.

## Risks

- **A forgotten promise.** The operator can fail to save a to-do. The turn records show when this happens, and its
  last turns are in every prompt, which covers the short term.
- **Many small conversations.** Up to 60 an hour. PR 3 checks that they do not appear as sessions on the Sessions board,
  in `ase who`, or in search results there, and hides them if they do.
- **Stale rows.** Board rows can be a refresh behind. Tools that act already check the current state themselves.

## Review Patterns

- An event kind that only records history must be excluded in `isInteresting`, unless its board is the operator's own.
- `Reply`'s conversation, model, provider, and usage can be filled when `Wake` returns an error.
- Fold a new assertion into the existing test of the same behavior; the test judge refused two tests that stood alone.
- `actor` is `agent` for any caller of the tools, so it does not tell the operator from another agent.
