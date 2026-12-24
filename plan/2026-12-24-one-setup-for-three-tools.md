---
title: One setup for opr, ase, and apl
status: active
tags: [setup, agents]
created: 2026-12-24
updated: 2026-12-24
next_step: The user pushes the tags (agent-plan v0.13.0, agent-session v0.3.0, then opr once Casks/apl.rb is in the tap). Then replace the cloud setup script with the one line and check a new session.
---

# One setup for opr, ase, and apl

## Goal

One install and one command prepare a machine for all three tools, in Claude Code and Codex. After that every repository
and every new cloud session works with nothing more to run.

## Status

All five steps are merged: agent-plan 19, agent-session 19, operator 109. None is released.

1. Tag agent-plan `v0.13.0` at a915009. Until then `apl` 0.12.0 can commit unfinished code and rebase the code branch when
   `.apl` is deleted and made again as a plain folder. Check that the "homebrew" job writes `Casks/apl.rb` to the tap.
2. Tag agent-session `v0.3.0` at 9f23852, then run `make release` in a clean clone on a Mac.
3. In operator, run `make install`, `opr --setup`, and `opr --once` against real data. Then tag `v0.15.0` at 7e17a03, only when
   `Casks/apl.rb` is in the tap: without it, installing `opr` with Homebrew fails.
   Someone who installed `apl` with npm under Homebrew's Node may first need `npm rm -g @ghmeier/agent-plan`.
4. Replace the setup script of the cloud environment "Default" with the one line from agent-session's README, and check that a new
   session has both plugins. Then do the same in `toboggan` and the second "Default", which also need `ASE_JOIN` and the relay host.

A cloud session cannot push tags, so steps 1 to 3 need the user's machine.

## Follow-ups

- agent-plan 18 (the Stop hook that repeats a conflict) conflicts with main. When adapting it: read the session id once, before the
  loop over clones; report and clear per clone; use a fixed fingerprint for each kind of failure; stop waiting for stdin after a second.
- agent-plan: git in the store should drop `GIT_DIR`, `GIT_WORK_TREE`, and `GIT_INDEX_FILE`, which git sets in custom hooks.
- agent-plan: `apl init` by hand still starts a new docs branch when origin cannot be reached.
- Not tried: Codex itself, a Mac for `cloud.sh`, and Homebrew's handling of the new dependencies.

## Where it stood before

| | `ase` 0.2.2 | `apl` | `opr` |
| --- | --- | --- | --- |
| Install | its own cask | its own cask | its own cask |
| Prepare Claude Code and Codex | `ase setup` | two commands for each, by hand | does not check |
| Each repository | nothing | `apl init` in every clone | `repositories`, once per plugin until `plan/2026-12-24-simpler-configuration.md` lands |
| Cloud session | a 55-line setup script, and `ASE_JOIN` | the same script, with a hook to run `apl init` | not used there |

## Approach

1. **`apl` starts by itself.** In a clone whose remote already has the `apl` branch, the session start hook does what `apl init`
   does. In a repository without one, the first `apl new` or `apl add` creates it, which the user asked for. A clone set to
   `--local` or another remote is left as it is.
2. **`apl setup`**, with `--check` and `--yes`, the same command as `ase setup`: installs the plugin in whichever of Claude Code
   and Codex is present, and asks before allowing `apl` to run without permission.
3. **The `opr` cask depends on `ase` and `apl`**, so `brew install --cask ghmeier/tap/opr` installs all three. The other two
   can still be installed alone, which is what a machine without a board needs.
4. **`opr --setup` covers all three.** It includes the result of `ase setup --check` and `apl setup --check` and, in a terminal,
   offers to run the setup of the one that is incomplete. Without a terminal it only reports, as now.
5. **A cloud environment needs one line.** An install script published with `ase` installs both programs and runs both
   setups with `--yes`. It replaces the long script, whose hook step 1 makes unnecessary.

Steps 1 and 2 are in agent-plan, step 5 in agent-session, and steps 3 and 4 in operator. Step 1 helps on its own and goes
first. Step 4 needs step 2 released.

## What stays manual

- Codex asks a person to trust a plugin's hooks. Neither tool can do that for them.
- `gh auth login`, the list of repositories, and pairing devices: `ase device invite` once, then `ASE_JOIN` in each cloud environment.
- Agents other than Claude Code and Codex have no plugin. `apl` and `ase send` work there as commands, but messages are not delivered.

## Risks

- `opr --setup` was decided to be a report and never to change what exists (`plan/2026-12-08-setup-command.md`). Step 4 keeps
  that for `opr`'s own file and lets the other tools change only what they ask about.
- Finding out whether a remote has the `apl` branch takes a network call at session start. It is made only in clones that have
  no local `apl` branch, with a short time limit, and a repository without one is remembered for a day.
- `ase setup --yes` lets agents run `ase` without asking. That suits a cloud session and is not the default anywhere else.
