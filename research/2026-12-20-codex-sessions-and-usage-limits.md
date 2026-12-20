---
title: "Codex sessions, operator turns, and usage limits"
status: draft
tags: [agents]
created: 2026-12-20
updated: 2026-12-20
---
# Codex sessions, operator turns, and usage limits

Read-only findings from Codex CLI 0.160.1 and `~/.codex`, for the plan
`plan/2026-12-20-codex-and-provider-fallback.md`. No model turn was run.

## Sessions

- Rollout files at `~/.codex/sessions/YYYY/MM/DD/rollout-<timestamp>-<id>.jsonl` hold the whole session.
  Every record has `type`, `timestamp`, and `payload`.
- The first record is `session_meta`: `id`, `cwd`, `git.branch`, `git.commit_hash`, `git.repository_url`
  (such as `git@github.com:Org/repo.git`), `source`, `originator`, `cli_version`.
- `source` is `cli` or `vscode` for a person's session, and a JSON object with `subagent` for subagents and
  guardian reviews, which must be left out.
- Busy: an `event_msg` with payload type `task_started` opens a turn and `task_complete` closes it, carrying
  `last_agent_message`. An open turn with a recent file modification time means busy.
- No record found for a session waiting on the person, so there is no blocked state yet.
- Names: `~/.codex/session_index.jsonl` lines `{id, thread_name, updated_at}`; the last line for an id wins.
- `~/.codex/state_5.sqlite` table `threads` has all of the above in columns (`cwd`, `git_branch`,
  `git_origin_url`, `archived`, `thread_source`, `name`), but reading it from Go needs a SQLite driver, and the
  rollout files and the index carry the same facts.
- Pull request mentions: transcripts contain pull request URLs, so the Claude provider's transcript scan and
  its per-file cache carry over. Rollouts are large (thousands of lines).

## Sending and starting

- `codex queue --thread <id or exact name> --message <text>` queues a message. It goes through the app-server
  daemon. Unknown: whether it reaches a session that no terminal has open.
- `codex -C <directory> "<prompt>"` starts an interactive session. There is no flag to name a session at
  start; `resume`, `queue`, `archive`, and `delete` accept a name once it is set.

## Operator turns

- `codex exec --json -m <model> -c model_reasoning_effort="<effort>" "<prompt>"` runs a turn and prints JSONL
  events. `codex exec resume <id> "<prompt>"` continues a thread.
- An MCP server can be given per run with `-c 'mcp_servers.opr.url="http://..."'`.
- Event names from the binary, not yet seen in a run: `thread.started` (carries the thread id),
  `item.started`/`item.completed` with item types `agent_message`, `command_execution`, `mcp_tool_call`,
  `turn.completed`, `turn.failed`. Field names unconfirmed.

## Usage limits

- Codex prints "You've hit your usage limit. ... try again at <local time>." The time is human-formatted.
- Better: every `token_count` event carries `rate_limits` with `primary` and `secondary`, each with
  `used_percent`, `window_minutes`, and `resets_at` in Unix seconds, plus `rate_limit_reached_type`. The error
  code string `usage_limit_reached` also appears.
- Claude Code: the operator's stream-json output has a `rate_limit_event` record type. No sample of a limit
  being hit was found, and whether it carries a reset time is unknown.
