---
title: ase and apl by choice, and quick session starts
status: active
tags: [setup, agents]
created: 2026-12-24
updated: 2026-12-24
next_step: Build steps 1 and 2. Step 3 waits for the user's approval of its design.
---

# ase and apl by choice, and quick session starts

Changes steps 1, 3, and 4 of `plan/2026-12-24-one-setup-for-three-tools.md`.

## Goal

Someone who wants only pull requests installs `opr` and never hears of `ase` or `apl`. Someone who turns on a plugin
that uses one of them gets it by answering yes in `opr --setup`. Neither tool makes a session wait to start.

## Approach

1. **operator.** The `opr` cask depends only on `gh`. `opr --setup` looks at `ase` only when `agent_sessions` is on, and at
   `apl` only when `agent_plans` is on and reads its documents with `apl`. When the program is missing it offers to install it
   with Homebrew, then to set it up. Without Homebrew or a terminal it says how. No new setting: having installed `ase` is the choice.
   A plugin registers the program with the host in `Setup`, in place of the registry that ignores which plugins are on.
2. **agent-plan.** The first doc of a repository without docs stays in the clone. `apl share` sends the docs to `origin` from
   then on, and is asked for once for each repository. A repository whose `origin` has docs works by itself, as now.
   Every fetch at session start has a short time limit, and an origin that did not answer is not asked again for a while.
3. **agent-session.** Limits enforced by code on what a message or a paired device can cause, and no wait for a mailbox at
   session start. The design waits for the user's approval.

## Steps

1. operator: `companions-by-choice`. Verify: host tests with fake programs, and `opr --setup` with only `pull_requests` on.
2. agent-plan: `claude/share-by-choice`. Verify: its tests, and a session start against an origin that never answers.
3. agent-session, after approval.

## Risks

- Docs that stay in the clone are lost with a cloud session's machine. `apl new` therefore tells the agent to ask the user
  about sharing right away.
- Clones already set up keep the sharing they have.
