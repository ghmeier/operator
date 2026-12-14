---
title: Workflow job logs
status: open
tags: [workflows]
branch: main
created: 2026-12-14
updated: 2026-12-14
---
# Workflow job logs

Plan: [plan/2026-12-14-workflow-job-logs](../plan/2026-12-14-workflow-job-logs.md)

## What was built

A finished GitHub Actions job's log can be read inside prs, and agents can read why a job failed.

- #71: the log screen. `enter` on a job in the run screen opens it with the first error line near the bottom of the view; otherwise at the first failed step; otherwise at the top. `e`/`E` jump between errors. It has scrolling, mouse copy, `o` to open the job, and `r` to reload. An unfinished job shows that its log is not available yet.
- #72: `read_job_log`, a read-only MCP tool that returns a run's failed jobs (or one named job) with their failed steps, their error lines and the step each falls in, and an excerpt that ends at the last error line.
- #73: `/` search with `n`/`N`, a run-screen cursor that moves over steps (`enter` on a step opens the log there), and `L` on the runs board for the first failed job's log. It also fixes the duration of jobs and steps that finished in the second they started.

## Key files

- `plugins/workflows/types.go`: `Job.ID`, `LogLine`, and `LogLineKind`.
- `plugins/workflows/github/logs.go`: fetches and parses the log. This is the only place that knows GitHub's log format.
- `plugins/workflows/logscreen.go`: the screen, with `logSearch` holding the search state and `logState` for loading, failed, no jobs, and loaded.
- `plugins/workflows/joblog.go`: `stepAt` and `excerpt`, used by the tool.
- `plugins/workflows/tools.go`: `read_job_log`, with `boardSettings.configuredRepository` shared with `start_workflow`.

## Gotchas

- `gh api` refuses to print a response that contains terminal escape sequences unless given `--allow-escape-sequences`. Job logs always contain them.
- GitHub gives logs only for finished jobs.
- Command lines appear as both `##[command]` and a bare `[command]` prefix.
- Step times have one-second precision, and the closing `##[error]Process completed with exit code N.` shares its second with the post steps and "Complete job". The screen's step lookup takes the first line at or after the step's start, so it can open a few lines early. The tool's `stepAt` credits a line to the first step whose completion plus one second is after it. They are inverse lookups and are not shared.
- `l` is reserved by the host for moving focus between panes; actions bound to it are rejected at startup.
- The log is wrapped once per width and cached as plain rows with their kinds; only the visible rows are styled. Keep it that way, because lipgloss rendering every row stalls the update loop on long logs.

## Next steps

- `TestRowsOfEachSectionKindSurviveBeingSavedAndRestored/queue` in `plugins/workflows/saved_test.go` failed in CI on 2026-12-12 (run 49024816340) and passes locally. It looks flaky on time handling (the expected and restored values print identically, so the difference is likely a monotonic clock reading or a location in a `time.Time`).
- Possible: a log for a job that is still running. GitHub's API has no endpoint for partial logs, so this would need another approach.
- Possible: the agent sessions or watcher could point agents at `read_job_log` when a `run_failed` event arrives; nothing lists tools for agents today.
