---
title: List repositories by their directories
status: active
tags: [configuration]
created: 2026-12-24
updated: 2026-12-24
next_step: Build it as one pull request, before the next release of opr.
---

# List repositories by their directories

## Goal

You list the directories you work in, and `opr` finds out which repositories they are. This replaces the top-level
`clone_root`, which is on `main` but not released.

```toml
repositories = [
  "~/git/storefront",                                 # a clone; its remote says which repository it is
  { path = "~/work/billing", remote = "company" },    # the remote to use, when it is not upstream or origin
  "acme/reports",                                     # not cloned: its pull requests, issues, and CI only
]
```

## Rules

- A text that starts with `~`, `/`, `./`, or `../`, and the `path` of a table, is a directory. Any other text is `owner/name`.
- The repository of a directory comes from the remote named by `remote`, else `upstream`, else `origin`. `upstream` comes first
  because in a clone of a fork the pull requests are on the original. The owner and name are the last two parts of the
  remote's address, whatever the host is, so an ssh alias works.
- A directory that is missing, is not a git checkout, or has no such remote is left out, so one file can serve several
  machines. `opr --setup` warns with the path and the fix. When
  nothing in the list can be used, `opr` still starts if no plugin needs the list; otherwise the reasons come first among the errors.
- Two entries that turn out to be the same repository are an error that names both.
- The checkout of a repository, for the `v` key, whole-file views, and new sessions, is its listed directory. Without one it is
  `<clone_root>/<name>` with the plugin's own `clone_root`, which defaults to `~/git`, as in the last release. A directory listed
  for another repository is never used that way, so two owners with one repository name do not share a clone.
- Agent plans lists every listed directory that has a `.apl`.
- `[github]`, `[workflows]`, and `[agent_plans]` keep their own lists in their present form. The top-level `clone_root` is removed.

## Not done

- A directory of many clones is not searched: every old clone would add requests to GitHub and rows to the boards.
- The default of `gh repo set-default` is not read. `remote` says the same without the host knowing about `gh`.

## Risks

- Someone who contributes to a fork itself, and has an `upstream` remote, gets the original. `remote = "origin"` fixes it, and
  `opr --setup` shows which repository each directory became.
- Remotes are read when `opr` starts, which runs git once or twice for each directory, at the same time.
