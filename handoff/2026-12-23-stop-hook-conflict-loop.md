---
title: Stop hook conflict loop in agent-plan
status: closed
tags: [agent-plans, hooks]
branch: main
created: 2026-12-24
updated: 2026-12-25
---
# Stop hook conflict loop in agent-plan

The fix is in the agent-plan repository, not in operator: https://github.com/ghmeier/agent-plan/pull/18,
branch `fix/stop-hook-conflict-loop`. It is open with all CI checks passing, and waits for the user to
merge and release it. No plan covers it; opr started the session with the bug report.

## The problem

The agent-plan plugin's Stop hook syncs docs at the end of every turn. When the sync hit a conflict
with `origin/apl`, the hook exited with code 2, which wakes a Claude Code session. The agent is told
not to resolve conflicts, so it ended its turn, and the hook failed and woke it again until Claude
Code's wake limit. The user's next message started the loop over.

## What changed

- The hook reports each failure once per session, then exits quietly until the failure changes or a
  sync succeeds.
- A conflict is the same one while the conflicting files and both sides' versions of them are the
  same. Edits to other docs do not trigger another report; a new remote version of the doc does.
- Fetch and push failures looped the same way and are also reported once until a sync succeeds.
- Reported failures are empty marker files in `<git-common-dir>/agent-plan/reported-failures/`
  (`src/lib/reported-failures.ts`). The hook deletes them after a successful sync.
  Each clone remembers its own when a session runs in a folder of several clones.

## How it was verified

- Three new tests in `test/sync.test.ts` fail without the hook change and pass with it. A fourth
  covers a folder with two clones, added after merging pull request 19. The full suite passes in CI.
- In live Claude Code sessions with a real conflict in a throwaway repository, two prompts produced
  19 turns before the change and 3 after.
- Not tested in a live Codex session. Codex's documentation says background hooks cannot start a new
  turn, so it should not have looped.

## Next steps

1. The user reviews and merges pull request 18.
2. The user releases a new `apl` version (0.12.0 is the latest and does not have the fix).
3. Update the installed `apl` on each device.
4. Remove the worktree at `/Users/ghmeier/git/agent-plan-stop-hook-loop` and close this handoff.

## Gotchas

- The fix is in the `apl` command, so updating the plugin alone does not stop the loop.
- A quiet hook does not mean the conflict is resolved. `apl sync` still fails and names the files.
- Claude Code's documentation does not say that `stop_hook_active` is set after a background hook
  wakes a session, so the fix does not rely on it.
