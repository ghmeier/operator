---
title: Request sources and cloud sessions
status: draft
tags: [requests, agent-sessions]
created: 2026-12-22
updated: 2026-12-22
---
# Request sources and cloud sessions

Background for `plan/2026-12-22-requests-board.md` and `plan/2026-12-22-cloud-sessions.md`.
Checked on 2026-12-22 with Claude Code 2.1.356.

## Where requests come from

| Source | How opr could read it | Sign-in | State |
| --- | --- | --- | --- |
| GitHub issues | `gh issue list -R <repository> --json number,title,body,url,labels,assignees,author,createdAt,updatedAt --limit 200 --search <qualifiers>` | the `gh` login | Fields confirmed from `gh issue list --help`. Pull requests are left out. |
| Linear | Only community command-line tools turned up, several of them, with different output | an API key | linear.app is blocked from the session that did this research, so its API is not checked. |
| Shortcut | `short api /search/stories -f query=<operators> -f page_size=100`, from `@shortcut-cli/shortcut-cli`, a community tool that sends any API request and prints JSON | the login of `short` | Fields read from the types of Shortcut's own `@shortcut/client`: `id`, `app_url`, `name`, `description`, `story_type`, `workflow_state_id`, `labels[].name`, `updated_at`, `formatted_vcs_branch_name`. State names come from `/workflows`. A story names no repository. |

`short api` lets opr lean on Shortcut the way it leans on `gh`. Nothing like it is confirmed for Linear.

GitHub issues on a public repository are written by anyone. Their text would reach an agent that can run
commands in a checkout, so an issue existing must never be enough to start work.

## Claude cloud sessions from the command line

- **Start:** `claude --cloud "<task>"`, run in a checkout, creates a session that clones the GitHub remote at the
  checkout's current branch. `--name` names it. It cannot be combined with `--print`: the program's own error
  says "To start a new cloud session from a description instead, drop --print". Its behavior without a terminal is
  untested.
- **Upload:** without the Claude GitHub App on the repository, it can upload the local repository instead,
  including uncommitted changes to tracked files.
- **Send:** `claude -p --cloud <session id or URL> --output-format json`, message on standard input. Prints
  `{ok, session_id, url}` or `{ok: false, session_id, error}`. It queues and does not wait for an answer.
- **List:** no command. `claude agents --json` covers this machine only. `ListAgents` shows cloud sessions only
  inside a session connected to Remote Control.
- **Read status or replies:** no documented command.
- **Answering:** a cloud session cannot reach opr's tool server, which is on a loopback address, and cannot answer
  with `SendMessage`.
- **Routines** can start a session over HTTP, but each needs its own bearer token, and that API is experimental.

### Finding cloud sessions through git

Cloud sessions can end their commits with `Claude-Session: https://claude.ai/code/session_...`. With the remote
branches fetched, this gives the branch, the time, and the session's address:

```
git log --remotes=origin --source --format='%S|%ct|%(trailers:key=Claude-Session,valueonly,separator=%x2C)' ^origin/<default branch>
```

Tried on a made-up repository: it finds the trailer, including when a later commit on the branch has none.
`%S` can also name `origin/HEAD`, which must be left out. A session is invisible until its first push, and stays
invisible when commit attribution is turned off.

## Codex cloud

Not settled. The documentation describes `codex cloud list --json`, but third-party posts from December 2026 say
`codex cloud` was replaced by `codex exec --cloud`. Check `codex --help` on a real installation first.

## Found along the way

`TestListSessionsReportsWhetherASessionIsLimitedAndUntilWhen` in `plugins/agentsessions/handoff_test.go` fails on
main since 2026-12-21 09:00 UTC. It compares a fixed date with the real clock.
