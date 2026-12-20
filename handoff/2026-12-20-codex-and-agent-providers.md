---
title: Codex, provider fallback, and external agents
status: open
tags: [agents]
branch: main
created: 2026-12-20
updated: 2026-12-20
---
# Codex, provider fallback, and external agents

## Context

Continues `plan/2026-12-20-pull-request-79-rework.md` and `plan/2026-12-20-codex-and-provider-fallback.md`
(both completed). Pull request #79 by Anna Xing was split and reworked into #80 to #86 and #90 to #92; Codex
support and usage-limit fallback came in #84, #87 to #89, #93, and #94.

## Done

Merged to main: #80 to #92.
- Board: merge state from GitHub (🚢, ⏫), search, ignored statuses, `columns` and `filters` lists in each board's own table, help line that fits, keys typed together.
- Agent sessions: several providers at once (`providers`), Codex sessions (`plugins/agentsessions/codex`), an external program provider, ⚡ and ❗ marks, open-session action, reply events, chat screen (`chat = true`, external provider only).
- Agent plans: documents provider (`documents = "apl"` or `"external"`, `plugins/agentplans/apl`).
- Operator: Codex provider (`plugins/operator/codex`), `provider` as an ordered list with fallback at a usage limit, one state file per provider.

## In progress

- #93 (`session-handoff`, against main): ⛔ on a session that reached its usage limit, `H` hands it off to the next configured provider after confirmation.
- #94 (`operator-tools-follow-up`, stacked on #93): `queued_for` from `message_session`, `start_session` `provider`, last replies for Claude and Codex sessions, operator instructions for limited sessions and `merge_state`, neutral document wording.

Both pass `go vet`, `gofmt`, and `go test ./...`, and are mergeable.

## Next steps

- After #93 squash-merges, rebase #94 with `git rebase --onto origin/main session-handoff` in its worktree.
- Close #79 with links to the replacement pull requests; the owner's call.
- Check against real runs: a Claude session or operator turn that hits its usage limit (detection is from wording only; `limit reached|<unix seconds>` is unverified), and a real Codex session on the board (#87 was verified against fixtures only).

## Gotchas

- Squash merges of stacked pull requests leave the next branch carrying merged commits: rebase with `--onto <old parent>` rather than resolving conflicts by hand. Point each stacked pull request at the branch below so the board nests it.
- The test judge compares against main, so a stacked branch can be refused for a test from the branch below; fix it in the branch that added it.
- `merge_state` `ready` includes GitHub's UNSTABLE and CLEAN without required reviews; the operator's auto-merge rule also requires approval and passing CI.
- `replyLineProvider` embeds `Provider` and hides `Watch`; a future provider with chat that reaches the tool server would lose chat silently.
- `start_session` does not check a provider's `Available()`.
