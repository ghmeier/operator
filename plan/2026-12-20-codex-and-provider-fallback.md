---
title: "Codex providers and fallback at usage limits"
status: draft
tags: [agents]
created: 2026-12-20
updated: 2026-12-20
next_step: Get the user's approval, including the real runs in step 1.
---
# Codex providers and fallback at usage limits

Research: `research/2026-12-20-codex-sessions-and-usage-limits.md`. Steps 7 to 9 of
`plan/2026-12-20-pull-request-79-rework.md` (external sessions, chat, documents provider) wait for step 2
here.

## Goal

- People who run several agents see every session on the boards at once, whatever tool runs it, and `c`,
  chat, and the tools reach each session through its own tool.
- Codex works as a session source and as the operator agent.
- When one provider hits its usage limit, the operator agent goes on with the next one, and a session that
  hits its limit can be handed to another tool with one key.

## Approach

### Sessions from every provider

`[agent_sessions]` lists sessions from every available provider together. `Session` gets the name of the
provider it came from, and sending, chat, and tools go through that provider.

```toml
[agent_sessions]
providers = ["claude", "codex"]   # optional; default: every provider whose program is installed
```

`provider` keeps working as a one-item list for existing files. The `external` provider is available when
`command` is set. A provider whose program is missing is left out without an error unless it is listed.

### Codex sessions provider

`plugins/agentsessions/codex` reads rollout files changed in the last day, their `session_meta` (directory,
branch, repository from `repository_url`), turn records for busy or idle, and names from
`session_index.jsonl`, leaving out subagent and review sessions. It scans transcripts for pull request
mentions with a per-file cache like the Claude provider's. It reads no SQLite, so opr gains no database
dependency. `Send` runs `codex queue`; `StartCommand` runs `codex -C <directory> <prompt>`.

### Codex operator provider

`plugins/operator/codex` runs `codex exec --json` with `model`, `effort` as `model_reasoning_effort`, and
opr's MCP server passed with `-c`, keeps the thread id from `thread.started` in its state file, and continues
with `codex exec resume`. Tool uses come from `mcp_tool_call` items.

### Usage limits and fallback

Each provider reports a usage limit as a neutral error, `UsageLimitError{ResetsAt time.Time}`, with the
reset time when the tool gives one (Codex: `rate_limits.*.resets_at`).

```toml
[operator]
provider = ["claude", "codex"]   # a string keeps working; a list is tried in order
```

A turn that fails with a usage limit runs again on the next provider, which is used until the first one's
reset time passes (or for an hour when the time is unknown). The next provider has no shared conversation,
so its first turn gets a handoff prompt with the operator's recent replies and the events it was handling.
The operator board says which provider is answering and why.

### Session handoff

A session that hit its limit shows ⛔ in place of its mark. On it, a key (to be chosen; `h` belongs to the host) starts a session with
another provider in the same checkout and branch, with a prompt that carries the branch, pull request, the
session's last messages, and the linked plan if there is one. Never automatic.

## Steps

1. Spike, no branch: one real `codex exec --json` turn with a trivial prompt and opr's MCP server, and one
   `codex queue` to a throwaway session, to record the event shapes and delivery as test fixtures. Look for a
   recorded Claude limit in stream-json or transcripts. Needs the user's approval, since it uses Codex usage.
2. `agent-sessions-multiple-providers`: `providers`, `Session.Provider`, routing.
3. `agent-sessions-codex`: the Codex sessions provider.
4. `operator-codex-provider`.
5. `operator-provider-fallback`: the neutral error from both operator providers, the provider list, handoff.
6. `session-handoff`: the limit mark and the handoff key.

## Risks

- `codex queue` may only reach a session a terminal has open. Step 1 checks it; if so, sending to a closed
  Codex session says so instead of queuing silently.
- Claude's limit format is unknown. If step 1 finds no sample, the Claude providers recognize the limit from
  the error text and give no reset time, and fallback uses the hour.
- Rollout scans are heavy. The provider reads only files changed in the last day, and caches per file.
