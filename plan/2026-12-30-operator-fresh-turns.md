---
title: Start every operator turn fresh
status: draft
tags: [operator]
created: 2026-12-31
updated: 2026-12-31
last_pr:
next_step: Get the plan approved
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

### Follow-ups

A follow-up is something the operator has to remember: a hold ("do not enable auto-merge on X until Y") or a promise
("when X is live, start Y once"). It works like a to-do, but the operator is the one who acts on it.

- Tools: `add_follow_up` (`text`, `waiting_for`, optional `pull_request`, optional `id` to update) and
  `finish_follow_up` (`id`, `outcome`). Both publish events.
- Saved in their own state file, with the storage code of `todoBook` shared rather than copied.
- Every prompt lists all open follow-ups in full.
- They appear on the Operator board below the user's to-dos, marked as the operator's, and the user can remove one
  with the key that marks a to-do done.

### What the prompt contains

In this order: the time, open follow-ups, open to-dos, live sessions, the recent conversation with the user, the
operator's last turns, the events or messages of this turn, and, for each pull request they are about, its current state
and history.

- Live sessions: one line each with ID, name, status, whether it is limited, repository, branch, and what it works on.
- Conversation: the last 10 user messages with the operator's replies. Last turns: 5 replies.
- Pull request state: the fields the instructions refer to, plus the board's cells.
- Pull request history: the last 15 events whose row key is the pull request or a session working on it, or whose text
  names it. A name matches as a whole, so `#79` does not match `#790`.
- Long details are shortened, and history as a whole is limited to 40,000 characters, dropping the oldest first. The
  prompt says when something was left out and that `search_events` has it.

Two host methods, each used by this change:

- `host.ProvideEventHistory(search)` and `host.EventHistory()`: the `events` plugin offers its search, and the operator
  uses it without importing the plugin. The query takes row keys, mentions, kinds, a time range, and a limit.
- `host.ReadRows(ctx, boardName) []ToolRow`: rows with their cells, read on the update loop for a caller on a
  background goroutine, through the same path as a tool call.

### Fresh turns

- `Provider.Wake` starts a new conversation every time. The Claude and Codex providers lose their saved IDs and their
  resume paths. The handoff text of `fallbackProvider`, `ProviderSettings.StatePath`, and
  `takeOverEarlierConversation` go too, because the prompt now carries everything a second provider needs.
- Transcripts are still saved, so that a turn can be reviewed.
- The fixed instructions say that nothing is remembered between turns, that a hold or promise must be saved as a
  follow-up before the turn ends, and that `search_events` has older history.
- The operator needs the `events` plugin. Without it, setup fails with an error that names the `plugins` list.
- No new settings.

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

### PR 2: Follow-ups
- **Branch:** `operator-follow-ups` (from `main`, after PR 1)
- **Scope:** Everything under "Follow-ups", and the instructions that say when to add and finish one.
- **Key files:** `plugins/operator/todos.go`, `plugins/operator/board.go`, `plugins/operator/prompt.go`
- **Tests:** A follow-up survives a restart and is in the next prompt until finished. The user can remove one from the board.
- **Done when:** It is released and the running conversation has copied its holds and promises into follow-ups.

### PR 3: Put state and history in the prompt
- **Branch:** `operator-prompt-context` (from `main`, after PR 2)
- **Scope:** The two host methods and everything under "What the prompt contains". Conversations still continue.
- **Key files:** `internal/plugin/host.go`, `internal/plugin/tools.go`, `plugins/events/store.go`, `plugins/operator/prompt.go`
- **Tests:** A pull request's prompt includes a message sent to its session. `#79` does not bring in `#790`. History over
  the limit drops the oldest and says so. `ReadRows` returns when opr shuts down.
- **Done when:** Prompts built from the real events database look right for ten recent turns.

### PR 4: Start every turn fresh
- **Branch:** `operator-fresh-turns` (from `main`, after PR 3)
- **Scope:** Everything under "Fresh turns", and the starter file's comment that each provider keeps its own conversation.
- **Key files:** `plugins/operator/claude/claude.go`, `plugins/operator/codex/codex.go`, `plugins/operator/fallback.go`,
  `plugins/operator/plugin.go`, `plugins/operator/prompt.go`, `internal/config/config.go`
- **Tests:** The exact command line of each provider has no resume argument on the second turn.
- **Done when:** About 30 recorded turns, run again with every acting tool switched off, lead to the same decisions as the
  originals, or the differences are understood.

## Switching over

1. Release PRs 1 and 2, and restart opr.
2. The user asks the operator to save every open hold and promise as a follow-up, and checks the list on the board.
3. Release PRs 3 and 4 and restart. The old transcript stays on disk.
4. After a day, compare tokens per turn from the turn records with the figures above, and look for repeated or missed
   messages to sessions.

## Risks and open decisions

- **A forgotten promise.** The operator can fail to save a follow-up. The turn records show when this happens, and its
  last turns are in every prompt, which covers the short term.
- **Many small conversations.** Up to 60 an hour. PR 4 checks that they do not appear as sessions on the Sessions board,
  in `ase who`, or in search results there, and hides them if they do.
- **Stale rows.** Board rows can be a refresh behind. Tools that act already check the current state themselves.
- **User decision:** whether follow-ups appear on the Operator board. The plan assumes they do.

## Review Patterns
