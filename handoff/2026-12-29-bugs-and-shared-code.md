---
title: Bug fixes, shared code, and staticcheck
status: closed
tags: [host, agent-sessions, pull-requests, workflows]
branch: main
created: 2026-12-29
updated: 2026-12-29
---
# Bug fixes, shared code, and staticcheck

## Context

The user asked for a step back to clean up after many features. Static analysis, benchmarks on the user's real
boards, and two read-only reviews showed that the structure holds up, so this became bug fixes and one cleanup.
Plan: plan/2026-12-29-bugs-and-shared-code.md. It lists what was left out on purpose, with reasons and measurements.

## Done

- #127, fixes: a description that failed to load can't be overwritten, and a failed save's text can always be
  reopened; a log screen takes only its own log; run limits up to 100 work; an unfinished last run is not
  remembered for an hour; same-named sessions can be told apart; the answer feed (`plugins/agentsessions/exchange.go`)
  lists sessions only when a new answer arrives, not every 5 seconds.
- #128, cleanup:
  - `internal/recent` is the one short-lived listing cache. Caches with other rules stay separate.
  - `queryOpenPullRequests` in `plugins/pullrequests/github` runs the three queries over open pull requests.
  - The description, log, document, and session chat screens embed `plugin.ScrollBody`.
  - `newNamedProvider` in `plugins/agentsessions/provider.go` works out what a session provider can do, once.
  - `make lint` runs staticcheck, in CI and in `ship.py verify`.
  - Claude's status "waiting" now counts as blocked.

## In progress

Nothing. Not released; tagging is the user's call.

## Next steps

- `gh` request bodies now go on standard input. Checked with a read-only query only, so the first real comment from
  `opr` is the first real test of a changing request.
- The remote branch `share-duplicated-code` is superseded by #128. The user hasn't said whether to delete it.
- Replacing `claude agents --json` with `ase list`, and unblocking sessions, are planned in ghmeier/agent-session:
  plan/sessions/listing-and-blocked-sessions.md there, waiting for the user's approval.
- Known and left alone: a description screen reopened during a save can show the old text if its load returns last;
  a short ordinary Claude reply that mentions a usage limit can mark its session as limited; a run with more than
  100 jobs shows only the first 100.

## Gotchas

- Drawing is not a bottleneck: 2.3 ms for the slowest tab's key press and frame, 0.28 ms for a message that changes
  nothing. Measure before optimizing it.
- The host uses only the first feed event with a given ID, so improving an event on a later poll does nothing.
- Replies from `external` sessions used to be noticed every 5 seconds as a by-product of the answer feed. They now
  arrive when a board refreshes or a new answer comes in.
- `ship.py push` refuses a branch that was rebased after it was pushed. Publish it under a new name.
