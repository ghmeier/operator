---
title: ase and apl by choice, and quick session starts
status: completed
tags: [setup, agents]
created: 2026-12-24
updated: 2026-12-24
next_step: Release the three tools together when there is a group to release, agent-plan first.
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
2. **agent-plan.** The first doc of a repository without docs stays in the clone. `apl init --remote origin` and `apl sync`
   share it; the agent asks the user once. A repository whose `origin` has docs works by itself, as now.
   The pull at session start stops after 5 seconds, and is skipped for 10 minutes after that.
3. **agent-session.** A session starts without waiting for a mailbox. It learns about one with the first prompt or tool call
   after the mailbox is known, once. What messages may cause stays as it is.

4. **operator asks what you want.** In a terminal, `opr --setup` is a short conversation:
   1. A list of boards and agents to tick, each with one line on what it adds. The ones in the file are ticked;
      in a new file that is `pull_requests`.
   2. When something ticked reads repositories: the ones already listed, and a line to add more, as directories of clones or
      `owner/name`. Each is checked as it is entered, and shows which repository it is. Nothing is searched for or assumed.
   3. The changes, and one question before they are written.
   4. For each companion program something ticked can use: install it and set it up? Then the report.

   Pressing enter throughout keeps everything as it is. Without a terminal it stays a report, for agents and scripts.
   Only `plugins`, `repositories`, and `[mcp] address` (when something ticked needs it) are edited, in place, so comments and
   everything else in the file stay. The result has to load and differ in nothing else, or nothing is written and the
   lines to paste are shown. This replaces the decision that setup never edits an existing file.
   A plugin says in code what its line is and what it needs; one that says nothing, such as the example, is not listed.

## Steps

All landed on 2026-12-24.

1. operator #110: `ase` and `apl` are offered only for the plugins that use them.
2. agent-plan #21, and #22 for a store that git did not finish checking out. #20 did the same with ten times the code and was closed.
3. agent-session #20: a session starts without waiting for a mailbox.
4. operator #111: `opr --setup` asks what to show and which repositories to use.

## Risks

- Docs that stay in the clone are lost with a cloud session's machine. `apl new` therefore tells the agent to ask the user
  about sharing right away.
- Clones already set up keep the sharing they have.
