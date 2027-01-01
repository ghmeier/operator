---
title: Pi, Antigravity and other harnesses
status: open
tags: [agents]
branch: claude/intelligent-allen-s4r30l
created: 2027-01-01
updated: 2027-01-01
---
# Pi, Antigravity and other harnesses

## Context

Pi, Antigravity and any other command-line harness can be used with opr, ase and apl. Each tool holds its own part.

## Done

- agent-session #36: `ase setup` installs a Pi extension (`internal/setup/agent-session.ts`) and an Antigravity hooks entry. `ase hook <agent>` accepts any harness.
- agent-plan #27: `apl setup` installs the skill and hooks for both (`src/lib/portable.ts`), and `--skills-dir` installs only the skill.
- operator #138: `plugins/portable` holds the session and operator providers for `pi`, `antigravity` and `external`.
- Tested with Pi 1.12.0 against a fake model and MCP server: setup, listing, queued mail, last reply, session exit, and the operator agent's command.

## In progress

Nothing.

## Next steps

- Try a real `agy` session. Its hooks, `agy -p` turns and `agy mcp add` have never run against the real program; the names come from its changelog and search results.
- Release ase, apl and opr. Pi and Antigravity sessions do not show in opr until ase is released.
- Find a way to keep the operator agent's Antigravity turns out of ase. They probably register as sessions and are told about the operator's own mailbox. No flag that turns agy's hooks off was found.

## Gotchas

- Pi loads the user's global extensions in `pi -p` too. The operator agent passes `--no-extensions -e builtin:mcp`, or each turn would register as an ase session. This also leaves out model providers that come from an extension.
- Pi's `opr` MCP entry needs `direct` exposure. The default, `codemode`, hides the tools from the operator agent.
- Files that setup installs end with a hash of their content. Setup updates them only while the hash matches. Files from builds before the merge have no hash and must be deleted by hand.
- The entries in Antigravity's `hooks.json` have no hash, so a release that changes them needs a way to recognise the old entry.
- Pi can retry after `agent_end`; use `agent_settled` to know that it is done.
- `TestMoveFromPrsUnlessReadOnly...` in operator fails when run as root, as in a cloud container.
