---
title: Setup forms, session links, and input reading
status: open
tags: [setup, agents, host]
branch: main
created: 2026-12-28
updated: 2026-12-28
---

# Setup forms, session links, and input reading

## Context

`plan/2026-12-28-labels-setup-owners-session-links.md`: five things the user noticed while using opr. Pull requests #114 to #118 are
merged. #119, the repository list in setup, waits for the user.

## Done

- **Labels (#114).** `plugins/pullrequests/rememberedlists.go`: a failed listing is not remembered; the last good one stays in use.
- **Request owners (#115).** `Request.Owners`, a column, and a filter. Shortcut reads `/members` once per refresh.
- **Session links (#116).** `Session.WorksOn` is what a session works on, `PullRequests` what it mentioned. The rule is
  `worksOnPullRequest` in `plugins/agentsessions/pullrequests.go`: recorded by the provider, on the head branch, or named for it.
- **Setup forms (#117, #119).** The host asks through `plugin.SetupQuestions`; `internal/setupform` implements it with `huh`; tests use
  `plugintest.AnswerSetup`. `internal/plugin/setupchoices.go` finds neighboring clones. `config.Changes.Repositories` is the whole list
  that should remain.
- **Input (#118).** `internal/terminalinput` completes an escape sequence cut at the end of a read.

## Next steps

- After #119 merges, set the plan to `completed` and this handoff to `closed`.
- `ase` could report `pr-link` records, so that sessions on other devices follow the same rule. A change in agent-session.
- `pr-link` records older than the last 2 MiB of a transcript are missed: 139 of 449 over 30 days.

## Gotchas

- `pr-link` in Claude Code's transcripts is undocumented. Without it, links fall back to branch and name.
- Codex and `ase` fill `WorksOn` with mentions, because they know nothing better.
- `works_on` in `list_sessions` leaves out sessions linked only by branch or name; the Session cell counts them.
- In `huh`, set a list's options before its value, or it hides the options above the first ticked one. A list longer than the window
  is drawn one line too tall, so `Tick` has a blank title to spare.
- `RunEditor` must set the editor's Stdin itself: Bubble Tea's input is no longer an `*os.File`, and os/exec would give it a pipe.
- To send mouse events in tmux, use `paste-buffer -S -r`.
