---
title: Labels that stay, a setup form, request owners, and tighter session links
status: active
tags: [pull-requests, setup, agents, requests]
created: 2026-12-28
updated: 2026-12-28
next_step: When setup-form-repositories is reported, rebase it onto main (117 was squashed), then refactor pass, terminal check, and pull request. Pull request 118 waits for the user to merge.
---

# Labels that stay, a setup form, request owners, and tighter session links

## Goal

- The `L` key stays available when GitHub fails to answer once.
- `opr --setup` asks with a form: ticks, a text field that checks what is typed, and yes or no buttons.
- The requests board shows and filters by who owns each request.
- A session is marked on a pull request only when it works on it, not when its conversation names it.

## Findings

- **Labels.** `loadRememberedLists` (`plugins/pullrequests/plugin.go`) remembers a failed `gh label list` as an empty list for an
  hour. `labelActionLabel` then hides `L` on every pull request of that repository without labels of its own.
- **Sessions.** `worksOnPullRequest` counts every pull request URL in the conversation. In the 61 Claude sessions of the last 14 days that
  name a pull request, 127 of the 258 pairs of session and pull request come from text alone. The other 130 have a `pr-link`
  record, which Claude Code writes itself. It mostly follows creating, pushing to, or editing a pull request, including by a
  subagent. Of the pull requests that sessions ran `gh pr view` on, 55 have no such record. The record is undocumented.
- Branch alone is not enough: sessions that work through worktrees often stay on `main`.
- `huh` v1.0.0 works with the Bubble Tea version in use and adds about 0.5 MB to a 25.5 MB binary.

## Approach

### Labels

A failed listing is not remembered: the last good list stays in use, and the next refresh asks again. Team members share the
code and get the same rule, which replaces the hourly retry that `TestMembersThatFailedToListAreRequestedAgainOnlyOnceTheirLifetimeHasPassed` pins.

### Request owners

`Request.Owners []string`, an Owner column after Status, an Owner filter with "no owner", and `owners` in `list_requests` and
`read_request`. GitHub issues give the logins of their assignees. Shortcut gives the names of the story's owners, from
`owner_ids` and one call to `/members` per refresh, made alongside `/workflows` and failing the same way.

### Session links

- `Session.WorksOn []PullRequestReference`, separate from `PullRequests`, which stays the list of what was mentioned.
- A session works on a pull request when `WorksOn` has it, when it is on the head branch in that repository, or when its name is the one
  `start_session` gives (`<repository>-<number>`) and the repository matches.
- The Claude provider fills `WorksOn` from `pr-link` records only.
- The external provider's `pull_requests` already means this in `docs/connecting-an-agent.md`, so it fills both.
- Codex and `ase` can only report mentions today, so they fill `WorksOn` with those and behave as now.
- `list_sessions` gains `works_on`, so that the operator agent messages the right session. Handing off a session names the
  first pull request it works on.
- The Mentions column of the sessions board does not change.

### Setup form

- `SetupStreams.Interactive` becomes a small `SetupQuestions` interface with three questions: tick from a list, type a value with a
  check, and yes or no. It is nil without a terminal, where the report stays as now. `huh` implements it in its own package,
  `internal/setupform`. Tests use a fake that answers.
- What to show: a list to tick, with what each plugin adds.
- Repositories: a list to tick, holding the ones in the file and the clones next to them, or in ~/git and next to the current clone when the file
  has none. "Add another" opens a field that takes a directory or `owner/name` and shows a mistake under it while typing goes on.
  Unticking one in the file removes it, so `config.Changes` gains `RemovedRepositories`.
- Writing the file, installing programs, and running fixes: yes or no buttons, with the same defaults as now.
- Ctrl+C at any question ends setup with exit code 130 and writes nothing further.

## Steps

1. `labels-survive-failed-listing`: Labels. Verified by a test that fails a listing after a good one, and one that fails the first.
2. `request-owners`: Request owners. Verified by provider tests of the exact commands, and `--once` with both providers.
3. `session-works-on`: Session links. Verified by provider tests, a table test of matching, and `--once` against live sessions.
4. `setup-form-questions`: the interface and the form for the existing questions. Verified by the setup tests, and by hand in a terminal
   with a temporary `--config`.
5. `setup-form-repositories`: ticking repositories and removing them. Starts from step 4. Verified by tests of `config.Edit` and setup.

Steps 1, 2, and 3 touch different packages and run in parallel. Step 4 can run beside them.

## Risks

- A session that was only given a pull request's link, for example to review it, loses its mark until Claude Code records a link.
- `pr-link` is undocumented. If it goes away, links fall back to branch and name; the provider test holds a real record's shape.
- Programs that setup runs between questions need the terminal back, so each question is its own short form. Step 4 checks this first.

## Left for later

- `ase` reporting `pr-link` records, so that sessions on other devices follow the same rule. That is a change in agent-session.
- Documents are matched to sessions by mention too. Nobody has reported a wrong one.
