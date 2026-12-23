---
title: Claude cloud sessions (experiment)
status: archived
tags: [agent-sessions]
created: 2026-12-22
updated: 2026-12-23
next_step: Replaced by plan/2026-12-23-agent-sessions.md.
---
# Claude cloud sessions (experiment)

Research: `research/2026-12-22-request-sources-and-cloud-sessions.md`.

## Goal

A Claude Code session in the cloud shows on the boards next to local ones, `c` sends it a message, its page opens
with one key, and `start_session` can start one. It is off until you configure it.

## Approach

A provider `claude_cloud` in `plugins/agentsessions/claudecloud`, beside `claude`, `codex`, and `external`. It uses
only documented commands and git.

- **Sessions:** `git log` over the fetched remote branches of the configured checkouts, reading the
  `Claude-Session` line of each commit. This gives the session's id, address, branch, and time. Status is unknown.
  Branches without a commit in the last 7 days are left out. The provider runs `git fetch` at most once per
  `refresh_interval`.
- **Send:** `claude -p --cloud <id> --output-format json` with the message on standard input. It reports that it
  queues messages, so the board says "Queued for".
- **Start:** the window command runs `claude --cloud <prompt> --name <name>`.
- **Tool server:** it reports that it does not reach opr's tool server, so messages do not ask for a `reply`.

```toml
[agent_sessions]
providers = ["claude", "claude_cloud"]

[claude_cloud]
repositories = ["~/git/storefront"]          # required; checkouts whose remote branches are searched
```

### What it cannot do

| | Local | Cloud |
| --- | --- | --- |
| Shows on the board | at once | after its first push |
| Busy, blocked, or limited mark | yes | no |
| Last reply, and answering the operator | yes | no; open its page |
| Read the plan in `.apl` | yes | only from the `apl` branch, so the prompt has to name it |

## Steps

1. **`cloud-sessions-read-and-send`**: list, open, and send. Verify: tests on exact commands and canned output, then
   one real cloud session that appears on its pull request and receives a message.
2. **`cloud-sessions-start`**: only if the check below passes. `start_session` with `provider = "claude_cloud"`, and `n`
   on the requests board asking which provider when several can start.

This can run beside the requests plan until step 4 there, which touches the same start code.

## Risks

- **Starting is the weak part.** Before step 2, start one by hand with `claude --cloud` in a
  `window_command` window, and check what the window does afterwards, which branch it clones, and whether it uploads the
  local repository.
- **Double starts.** A new cloud session is invisible until it pushes, and opr's own guard lasts 10 minutes. A request's saved
  start covers requests. For pull requests and documents, step 2 has to save the start as well.
- **Attribution turned off** hides the sessions. A setup check cannot see this, so the README says it.

## Decide afterwards

Whether this is useful without status and replies. If not, stop here and wait for a command that lists cloud sessions.
