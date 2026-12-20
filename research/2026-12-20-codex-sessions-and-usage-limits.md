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

## Spike results (real runs, 2026-12-20)

`codex exec --json` printed, one JSON object per line:

```
{"type":"thread.started","thread_id":"01a29524-..."}
{"type":"turn.started"}
{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"I'll call ..."}}
{"type":"item.started","item":{"id":"item_1","type":"mcp_tool_call","server":"opr","tool":"list_pull_requests","arguments":{},"result":null,"error":null,"status":"in_progress"}}
{"type":"item.completed","item":{"id":"item_1","type":"mcp_tool_call","server":"opr","tool":"list_pull_requests","arguments":{},"result":{"content":[{"type":"text","text":"[...]"}],"structured_content":null},"error":null,"status":"completed"}}
{"type":"item.completed","item":{"id":"item_2","type":"agent_message","text":"The tool listed 25 pull requests."}}
{"type":"turn.completed","usage":{"input_tokens":51954,"cached_input_tokens":43009,"cache_write_input_tokens":0,"output_tokens":101,"reasoning_output_tokens":0}}
```

- The reply is the last `agent_message` item's `text`. A tool use is an `mcp_tool_call` item; `error` and
  `status` say whether it failed.
- `codex exec resume --json <thread id> "<prompt>"` prints the same stream with the same `thread_id` and keeps
  the conversation.
- `codex exec` loads the person's own MCP servers from `~/.codex/config.toml` (it logged OAuth refresh errors
  for two of them), so the operator provider must run with only opr's server.
- `codex exec` reads standard input ("Reading additional input from stdin"); the provider must give it none.
- `codex queue` to a thread no terminal has open prints `Queued message <id> for thread <id>.` and exits 0,
  but nothing reached the rollout after 10 seconds. A message to a closed Codex session waits until the
  session is opened, so opr must say "queued", not "sent".
- A session started by `codex exec` has `source: "exec"` and `originator: "codex_exec"` in `session_meta`.
  The sessions provider must leave those out, or the operator agent's own threads show as sessions.
- `token_count` carried `rate_limits`: `{"limit_id":"codex","primary":{"used_percent":0.0,"window_minutes":10080,"resets_at":1798403302},"secondary":null,"rate_limit_reached_type":null,...}`.
- No Claude usage-limit sample was found. The Claude providers will recognize a limit from the error text,
  without a reset time, until a sample turns up.
