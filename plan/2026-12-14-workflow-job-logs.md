---
title: Workflow job logs
status: completed
next_step: Done once #73 merges; see the handoff
tags: [workflows]
created: 2026-12-14
updated: 2026-12-14
---
# Workflow job logs

## Goal

Read a finished job's log inside prs instead of opening GitHub: from a job or a step in the run screen, or straight from a run on the runs board, landing on the error. Search the log, jump between errors, and copy lines with the mouse. Agents can read a failed job's log through an MCP tool.

## Approach

No host changes and no new configuration. Everything is in the workflows plugin and its GitHub provider.

### What GitHub returns (checked 2026-12-14, gh 2.105.0)

- `gh api repos/{owner}/{repo}/actions/jobs/{job_id}/logs` returns the job's whole log as plain text. Every line starts with an RFC 3339 timestamp with seven fractional digits and a space; the first line starts with a byte order mark.
- Markers at the start of the text: `##[group]Title`, `##[endgroup]`, `##[error]`, `##[warning]`, `##[notice]`, `##[debug]`, `##[command]`.
- Logs contain ANSI escape sequences (58 of 359 lines in a sample release job). `gh api` refuses to print them unless given `--allow-escape-sequences`.
- Logs exist only once a job has finished (the same rule `gh run view --log` follows). Expired logs return an error.
- Step start and end times in the jobs listing have one-second precision, so a step's first log line is the first line whose time is at or after the step's `StartedAt`.

### Neutral types (`plugins/workflows/types.go`)

```go
type Job struct {
	ID int64 // new; the provider fills it from the jobs listing
	...
}

type LogLineKind int

const (
	LogLinePlain LogLineKind = iota
	LogLineGroup
	LogLineCommand
	LogLineError
	LogLineWarning
	LogLineNotice
	LogLineDebug
)

type LogLine struct {
	Time time.Time
	Kind LogLineKind
	Text string
}
```

Provider method: `JobLog(run Run, job Job) ([]LogLine, error)`. The GitHub provider strips the byte order mark, the timestamp, every escape sequence (`ansi.Strip`), and the marker, maps the marker to the kind, and drops `##[endgroup]` lines. A line without a parsable timestamp keeps the previous line's time.

### Log screen (`plugins/workflows/logscreen.go`)

- Opens with a run, a job, and a starting point: the start of a step, or the job's landing line.
- Landing line for a job: the first error line; otherwise the first line of the first failed step; otherwise the top.
- An unfinished job does not load: the screen says "Logs are available once <job> finishes." `r` reloads the job and, once it has finished, its log.
- Body: lines wrapped to the width, cached per width because logs run to tens of thousands of lines. Group lines bold, errors red, warnings yellow, command and debug lines dim. No timestamps.
- Keys: the `ui.Viewport` scroll keys, `/` search, `n`/`N` next and previous match, `e`/`E` next and previous error line, `o` open the job in the browser, `r` reload, `esc`/`q` back. Mouse wheel scrolls and drag copies through `ui.LineMouse.HandleScrolled`.
- Search: case-insensitive substring over the unwrapped lines. While the search line is focused the screen reports `Typing()`. Enter keeps the query and jumps to the first match at or after the top line; esc clears it. Matches are highlighted and the status line shows "match 3 of 12".
- Status line: the viewport position, or the match count while a search is active.

### Entry points

- Run screen: the cursor moves over jobs and over the expanded job's steps. `enter` on a job opens its log at the landing line; `enter` on a step opens it at that step's first line (a skipped step, which has no start time, opens at the landing line with a notice).
- Runs board: a new `l` action, "log", opens the log of the run's first failed job, or its first job when none failed. The screen loads the jobs first.

### Agent tool

`read_job_log`, read-only, in `plugins/workflows/tools.go`:

```go
type readJobLogInput struct {
	Repository string `json:"repository"`        // owner/name, one of the configured repositories
	RunID      int64  `json:"run_id"`            // the number at the end of the run's URL
	Job        string `json:"job,omitempty"`     // a job name; the run's failed jobs when left out
	Lines      int    `json:"lines,omitempty"`   // lines from the end of each log, default 100, at most 1000
}
```

It returns, per job: name, status, the names of failed steps, every error line with the step it falls in, and the last `lines` lines as text. Unfinished jobs are listed with a note that their log is not available yet.

## Steps

1. **Provider and log screen** (done, #71) — branch `job-logs` from `main`. `Job.ID`, the log types, `JobLog` in the provider interface and the GitHub provider, the fake provider in `support_test.go`, the log screen with scrolling, error jumps, copying, and reload, and `enter` on a job in the run screen. Verified by provider tests on a canned log (timestamps, markers, escape sequences, byte order mark, the exact `gh` command), screen tests on landing and error jumps, and a manual look at a real failed job.
2. **Search, steps, and the board key** (done, #73) — branch `job-log-navigation` from step 1. `/` search with `n`/`N`, the run-screen cursor over steps with `enter` on a step, and `l` on the runs board.
3. **Agent tool** (done, #72) — branch `job-log-tool` from step 1, in parallel with step 2 (different files). `read_job_log` with tests through the tool server.

## Risks

- **Log size.** A long job can produce tens of thousands of lines. Step 1 caches the wrapped lines per width and renders only the visible rows; verified with a generated log of 50,000 lines in a test that checks the screen stays responsive (render time, not a benchmark).
- **Step boundaries by time.** One-second precision can put a line from the end of one step at the start of the next. That only shifts where a step opens by a line or two, which is acceptable for jumping.
- **gh refusing escape sequences.** Covered by passing `--allow-escape-sequences`, asserted in the provider test.

## Notes and decisions

- 2026-12-14: The person chose both entry points (run screen and `l` on the runs board), search, jumping to a step, and the agent tool.
- 2026-12-14: `n`/`N` are search matches, following less and vim; errors use `e`/`E`.
- 2026-12-14: Escape sequences are stripped rather than rendered, so wrapping, search, and selection work on plain text; color comes from the line kind.
- 2026-12-14: Checked step 1 against a real failed `go test` job. Three fixes went back to the implementer. Lines that start with `[command]` (no `##`) are commands too. The landing and `e`/`E` jumps now put the error line near the bottom of the view, because the failure output sits above the closing error annotation. Styling moved to the visible rows only, so long logs do not stall the update loop.
- 2026-12-14: The runs-board key is `L`, not `l`: the host reserves `l` for moving focus between panes and rejects an action bound to it.
- 2026-12-14: The agent tool credits a line to the first step whose completion time plus one second is after the line, so the closing error annotation goes to the failed step, not to "Complete job" (which starts in the same second). Its excerpt ends at the last error line, because post-job cleanup follows it.
- 2026-12-14: Opening the log at a step lands a few lines early when steps start in the same second (checked: `enter` on Test shows the end of "Check formatting" above it). Accepted, as the risk above expected.
- 2026-12-14: Fixed in #73: jobs and steps that finished in the second they started were shown as still running, with a duration counting up from their start.
- 2026-12-14: Left alone: `TestRowsOfEachSectionKindSurviveBeingSavedAndRestored/queue` in `plugins/workflows/saved_test.go` failed in CI on 2026-12-12 and passes locally; it looks flaky on time handling.
