---
title: Fresh operator turns
status: picked-up
tags: [operator]
branch: main
created: 2026-12-31
updated: 2026-12-31
---
# Fresh operator turns

## Context

The operator agent kept one conversation that grew to 367k tokens and was compacted about twice a day. With the `events`
plugin on, every turn now starts a new conversation, and the prompt carries what the turn needs. The design is in
[the plan](../plan/2026-12-30-operator-fresh-turns.md), and its notes hold the measurements and three rounds of review.

## Done

- #132: messages to and from sessions, the user's messages, started sessions, and a record of each turn (what woke it,
  tool calls, tokens, conversation ID) are saved as events. `search_events` returns the record with `include_data`.
- #133: to-dos have an assignee: the user, the operator, or a session.
- #134: fresh turns. `plugins/operator/recall.go` gathers what a turn needs, `freshprompt.go` writes it, and
  `host.ReadRows` and `host.SearchEvents` are the host methods behind it.

All three are merged. The code on main is the same as the reviewed head of #134.

## In progress

Not released, and the running opr still has the old version.

## Next steps

1. Before restarting opr, have the operator save its open holds and promises as to-dos. The old conversation is not
   carried over.
2. Release and restart. No real turn has run on the new version yet, so watch the first few.
3. After a day, compare tokens per turn in the turn records with the old average of about 330k, and look for repeated or
   missed messages to sessions.
4. Possible follow-ups: record a turn that is cut off by quitting opr; let the operator own the saved conversation ID
   instead of each provider.

## Gotchas

- With `events` off, one conversation continues as before and gets the shorter prompt. Added context would pile up in it.
- An event kind that only records history must be excluded in `isInteresting`, or the operator wakes itself.
- Claude's `usage` on the result line covers one turn, but `modelUsage` and `total_cost_usd` add up over a resumed
  conversation. Codex usage on a resumed thread is probably a running total; this was not checked.
- A request is closed only by a turn that finished. After 3 failed turns the operator stops retrying it.
- `host.Row` and `host.Rows` are for the update loop only. The turn's goroutine uses `ReadRows`, which gives up after 10
  seconds when an editor holds the terminal.
- The fixed instructions must stay the same text on every turn, or they fall out of the prompt cache.
