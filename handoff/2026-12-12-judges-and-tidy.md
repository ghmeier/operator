---
title: Comment and test judges in prs, and the tidy-up against them
status: closed
tags: [judges, tests, comments]
created: 2026-12-12
updated: 2026-12-12
---
# Comment and test judges in prs, and the tidy-up against them

Continues plan/2026-12-12-judges-and-tidy.

## What was built

- The `judges@pavilion-dev-tools` plugin is enabled in `.claude/settings.json` (#62), and
  `.claude/judges.json` sets `comment_extensions` to Go so the comment judge reads Go with
  plugin 0.1.0. `CLAUDE.md` and the agent and skill instructions follow the bundled strict
  rubrics: no comments by default, no negative twin for a positive test.
- CoProcure/claude-plugins#2 (branch `go-support`, worktree
  `~/git/claude-plugins.go-support`) teaches the test judge Go (`_test.go`, `func Test`),
  adds `go` to the comment judge's defaults, skips Go directives and pointer dereferences that
  were read as comments, and bumps the plugin to 0.2.0. Open, waiting on the user.
- Every package was tidied against the rubrics (#63 to #69): top-level tests went from 1718
  to 1397, comment lines from 2605 to 54.

## Gotchas

- The test judge sees one test file and its production code, so its "covered already" and
  merge verdicts are unreliable. Code reviews that broke production code on purpose found
  about 20 tests across the branches whose coverage was real; all were restored. A merge is
  weakest when its negative case uses a configured value equal to the default.
- Existing tests can be judged by hand: build a commit without the files and one restoring
  them with `git commit-tree`, then run `judge-new-tests.sh <without> <restored>`. The script
  used is in this session's scratchpad and is not kept; the method is three git commands.
- Agents that strip comments with a script bypass the Edit hook, but the hook still judges the
  commit's diff on `git commit`; several agents wrongly reported that the judge never ran.
  `~/.claude/comment-judge.log` shows every judgment.
- Until 0.2.0 is installed, the test judge does nothing for Go on `gh pr create`.

## Next steps

1. Merge CoProcure/claude-plugins#2, then `/plugin update judges` (or reinstall) so prs runs
   0.2.0. `.claude/judges.json` can then go, since `go` is a default.
2. Open a pull request in prs that adds a Go test and confirm the test judge lists and judges
   it; `~/.claude/test-judge.log` records the run.
