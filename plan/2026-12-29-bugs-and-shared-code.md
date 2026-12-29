---
title: Fix four bugs, stop repeated session listings, and share duplicated code
status: active
tags: [host, agent-sessions, pull-requests, workflows]
created: 2026-12-29
updated: 2026-12-29
last_pr: 127
next_step: Review and open the cleanup pull request (branch share-duplicated-code)
---
# Fix four bugs, stop repeated session listings, and share duplicated code

## Goal

Failed loads can no longer lead to a wiped pull request description or the wrong job's log, `opr` stops
starting `claude` every five seconds, and code that exists in several copies exists once. Nothing else a
user sees changes.

## Approach

No rewrite. The package boundaries, the plugin contract, and the locking hold up. The work is bug fixes, one
running cost, and a short list of real duplicates.

Measured on 2026-12-29 at cf14652, with the user's configuration and saved rows (Apple M1 Pro, machine under
heavy load, so times are upper bounds):

| What | Cost |
|---|---|
| Key press and frame, workflows tab (the slowest) | 2.3 ms |
| Key press and frame, agent plans tab (806 docs, 7 shown) | 0.65 ms |
| A message that changes nothing | 0.28 ms |
| Building the host and restoring saved boards | 94 ms |
| `opr` when idle | about 1.7% of one core |
| One `claude agents --json` | 0.22 s, 0.13 s of it CPU |

Drawing is far below a 16 ms frame, so it is left alone. A prototype that laid out each tab once per update
saved about 10% of a message's cost. The answer feed is the one clear waste: `ase inbox` returns seven days
of messages, so nearly every 5-second poll lists sessions again, which costs more than `opr` itself.

## PRs

Two pull requests, in order, because they change many of the same files:

- **Fixes**, branch `failed-loads-and-session-listing` (from `main`): parts 1 to 3.
- **Cleanup**, branch `share-duplicated-code` (from the fixes branch, or `main` once that merges): parts 4 to 8.

### 1. Keep a description that failed to load from being overwritten
- **Scope:** `descriptionScreen` gets `descriptionLoaded bool`, set only when a description arrives without an
  error. `e` and the `images.LoadedMessage` case require it instead of `!loading`.
- **Key files:** `plugins/pullrequests/descriptionscreen.go`
- **Tests:** `e` after a failed load opens no editor.

### 2. Workflow fixes
- **Scope:**
  - `logLoadedMessage` carries its `*logScreen` and other screens ignore it, as `leaveConfirmedMessage` does
    in `plugins/pullrequests/diffscreen.go`.
  - `Runs` uses the shared recent-runs page only when `query.Limit <= recentRunsPageSize`. The documented
    limit goes up to 100, and today more than 50 is cut without a word.
  - `latestRunFallbacks` remembers a run for an hour only if it has finished or does not exist.
  - `readJobLogs` downloads at most 4 logs at once, with the existing `slots`.
  - `listingBody` keeps parsed runs instead of raw JSON, so a 304 answer is not decoded again. Return a clone,
    because `Runs` filters its slice in place.
  - The message "input ... is must be a number" reads correctly.
- **Key files:** `plugins/workflows/logscreen.go`, `workflowsboard.go`, `tools.go`, `github/runs.go`, `github/listing.go`
- **Tests:** a late answer from a closed log screen is ignored; a limit of 100 asks GitHub for 100; an
  unfinished last run is looked up again.

### 3. List sessions only for new answers
- **Scope:**
  - `answerFeed` keeps the event it built for each answer ID, lists sessions only when an unseen ID appears,
    drops IDs that left the inbox, and still returns every event, because the host trims its seen list by them.
  - `withSession` adds the provider or ID to labels that repeat, as `docLabels` does in
    `plugins/agentplans/openlinkedplan.go`. Today choosing the second of two sessions with the same label acts
    on the first.
- **Key files:** `plugins/agentsessions/exchange.go`, `message.go`
- **Tests:** a second poll with the same answers lists no sessions; choosing the second same-named session
  reaches that session.

### 4. One short-lived listing cache
- **Scope:** a generic type in a new `internal/recent` package that holds its lock while fetching, returns a
  clone, stores nothing on an error, and can forget. It replaces the copies in `plugins/agentsessions/claude/claude.go`,
  `plugins/agentsessions/external/external.go`, `plugins/agentplans/load.go`, `plugins/workflows/github/runs.go`,
  and `plugins/workflows/github/workflows.go`. Caches with other rules stay: remembered lists, login
  resolver, listed repositories, session memory, last-run fallbacks.
- **Tests:** the existing plugin tests cover the behavior; test the type itself only for what they miss.

### 5. Pull request provider and diff screen
- **Scope:**
  - `queryOpenPullRequests[Node any]` in `plugins/pullrequests/github` replaces the three copies in
    `LineCounts`, `CIStates`, and `Timeline`. `graphQLMutation` stays separate.
  - `sendJSON` passes the JSON on standard input with `shell.RunWithInput` and `--input -`, not a temporary file.
  - `diffScreen` reuses `measuredList` from `changesetscreen.go`, so files are measured once per width.
- **Risk:** `--input -` cannot be tried on a real pull request while verifying. Check it against `gh api --help`.

### 6. Scrolling screens share the host's scroll body
- **Scope:** embed `plugin.ScrollBody` in the description, log, document, and session chat screens, and share
  the one indent-and-wrap helper of the two chat screens through `internal/ui`. Keep what differs: the log
  screen styles only visible rows, the document screen has a second notes viewport, the session chat has a
  header and an input line. If embedding makes a screen longer, leave that screen as it is.

### 7. Session providers and leftovers
- **Scope:**
  - Work out what each session provider can do once, as fields on `namedProvider`, and add the reply line in
    `combinedProvider.Send`. Delete `replyLineProvider`, which hides any optional method it does not forward.
  - The operator loop waits on `quit` only. Delete `stop`, which only tests close, and the unused `hasQueued`.
  - Apply `go fix ./...`, and remove the unused test helpers `replyTo` and `logWithTexts`.

### 8. staticcheck
- **Scope:** a `make lint` target runs `go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...` with its default
  checks, so the module's own requirements do not grow. The test workflow and `scripts/ship.py verify` both call
  it, and `CLAUDE.md` mentions it. Fix what it reports instead of excluding it.

## Left out on purpose

- **Replacing `claude agents --json` with `ase list`.** Compared on live sessions: `ase` said idle for four sessions
  that Claude said were busy, gives a generic name instead of the session's own, leaves out background sessions,
  and has no usage limit or directory, which handing off needs. It could work if `ase` reported those.

- **Generics for rows and column data.** About 140 type assertions exist, nearly all `row.(Row)` in a plugin's own
  columns. Typed boards would touch every plugin and prevent no bug found here.
- **Caching drawn cells or shrinking `ui.Segment`** (568 bytes, mostly its style). Frames are already fast.
- **Contexts through every provider**, so that closing a screen stops its load. Commands already stop after two minutes.
- **A shared helper for concurrent loads.** The copies are a few correct lines each and treat errors differently.
- **Replacing the `shell.Run` variables with an injected runner.** 35 test files use them, and the slowest package takes 15 s.
- **Splitting `internal/plugin/model.go`** (978 lines). It reads well, and moving code would conflict with open work.
- **Unproven costs:** rendering many comments' markdown again, matching plans to requests, decoding a Claude
  transcript twice. Measure before changing them.

## Risks and open decisions

- An ordinary short Claude reply that mentions a usage limit can mark its session as limited (1 case in 332
  recent transcripts). A fix needs a transcript of a real limit message, to see how Claude Code marks it.

## Review Patterns

- A flag that gates a key must be set by every message that fills the screen, and must not block text the person
  already typed.
- The host uses only the first event with a given ID, so a feed gains nothing by improving an event later.
