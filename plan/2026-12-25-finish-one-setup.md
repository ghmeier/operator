---
title: "Finish one setup: releases that install, and nothing to paste"
status: active
tags: [setup, agents]
created: 2026-12-25
updated: 2026-12-25
next_step: The user replaces HOMEBREW_TAP_TOKEN in agent-plan and agent-session; then fix both casks and release opr v0.15.0
---

# Finish one setup: releases that install, and nothing to paste

Follows `plan/2026-12-24-one-setup-for-three-tools.md`, whose code is all merged.

## Goal

`brew install --cask ghmeier/tap/opr` and `opr --setup` lead to a working machine, with every step that setup recommends
possible, and no command left to copy when setup could run it.

## Approach

1. **Homebrew serves the released versions.** `apl` 0.13.0 and `ase` 0.3.0 are on GitHub, and `apl` on npm, but both Homebrew
   steps failed with 403: `HOMEBREW_TAP_TOKEN` in agent-plan and agent-session cannot write to `ghmeier/homebrew-tap`.
   The tap has no `apl` cask and has `ase` 0.2.2, so the install and update commands that `opr --setup` gives for `apl` fail.
   - The user replaces the token in both repositories with one that has read and write access to the tap's contents.
   - agent-plan: rerun the failed job of run 51618323892. It is separate from the release.
   - agent-session: do not rerun the workflow, because it would build again and the release already has its files. Update
     `Casks/ase.rb` by hand to 0.3.0, with the four checksums in the release's `checksums.txt`. Remove the empty draft release.
2. **`opr --setup` registers its MCP server.** Today it prints `claude mcp add ...` to paste. A `Finding` can carry the
   commands that fix it. In a terminal, setup shows them and asks once for each such finding, then runs them and checks again.
   Without a terminal the report is as now. Used by the Claude Code finding (missing, or at another address) and by
   a new one for Codex, which has no check today. No new setting. Nothing runs without a yes.
3. **Two small gaps from earlier reviews.**
   - operator: `start_session` with a short repository name ignores plan rows when it looks for two repositories of that name.
   - agent-plan: `apl init --remote origin` starts an unrelated docs branch when origin cannot be reached. It should stop and say so.
4. **Release `opr` v0.15.0** once both casks are right.

## Steps

1. The tap. Verified by reading the casks, then by an install on a Mac.
2. operator, branch `claude/zealous-cray-s91bak`: setup runs the fixes. Host behavior is tested with fake findings, the exact
   commands in the provider tests.
3. operator, a branch of its own: `start_session`. agent-plan, branch `claude/init-unreachable-origin`: `apl init`. Independent of step 2.
4. The user tags `v0.15.0`; a cloud session cannot push tags.

## Left out on purpose

- Dropping `GIT_DIR` and the like for git in the store: apl's own hook already does it, so only custom hooks are affected.
- Any shared installer or merged program: each tool stays usable alone.

## Risks

- The Codex command for adding an HTTP server has to be tried with the real program before step 2 relies on it.
- Replacing a registration at another address removes it first, so a failed add leaves none. Setup then has to say so.
