---
title: Name repositories once, and see every configuration error at once
status: active
tags: [configuration, host]
created: 2026-12-24
updated: 2026-12-24
next_step: Step 1 is being built on a local branch from the head of pull request 103; its pull request opens after 103 merges.
---

# Name repositories once, and see every configuration error at once

## Goal

You list your repositories once, at the top of the file, and every plugin that needs them uses that list. When the file
has several mistakes, `opr --setup` and `opr` name one from each plugin in the same run.

Today, turning on every plugin takes the same repository in four tables and `clone_root` in two, and four rounds of
`opr --setup`, because each run stops at the first plugin that fails.

## Approach

### The file

```toml
plugins = ["pull_requests", "requests", "agent_plans", "agent_sessions", "workflows"]
repositories = ["acme/storefront", "acme/billing"]
clone_root = "~/git"                 # default

[github]
review_team = "engineering"          # optional
```

A plugin's own setting still works and replaces the shared one entirely; the two are never merged. Every existing file
keeps its meaning.

| Reader | Without its own setting | Its own setting |
| --- | --- | --- |
| `[github]` | `repositories` | `[github] repositories` |
| `[workflows]` | `repositories` | `[workflows] repositories`, and each section's |
| `[github_issues]` | one source without a search for each of `repositories` | `[[github_issues.sources]]` |
| `[agent_plans]` | the checkouts `<clone_root>/<name>` of `repositories` that have a `.apl` directory | `[agent_plans] repositories`, as strict as now |
| `[pull_requests]`, `[requests]` | `clone_root` | their own `clone_root` |

`[[shortcut.sources]]` stays required: a repository does not say which Shortcut stories belong to it.

Shared entries are `owner/name`, checked once in `internal/config` for form and duplicates.

### Agent plans

A shared repository without a checkout, or whose checkout has no `.apl`, is left out and `opr --setup` warns with its
path and the fix (clone it, or run `apl init`). If none qualifies the board is empty and still opens. Two repositories
with the same name under different owners share one checkout path, so it is listed once. With `documents = "external"`,
which needs no `.apl`, every existing checkout counts.

### Code

- `config.File` gains `Repositories []string` and `CloneRoot string`. The host exposes `Repositories()` and `CloneRoot()`.
- `ProviderFactory` of `pull_requests` and `requests` takes the shared repositories as a second argument. Providers decide
  what a missing list of their own means, so the host learns nothing about any table.
- Findings and errors about a list say which one to edit, and stop naming `[github] repositories` when the shared list
  was used.

### Errors

`Host.setUp` runs every enabled plugin's `Setup` and joins the failures. After a failure it skips the check for unknown
tables and the validation of contributions, because both would report consequences of the first mistake. `--setup` lists
each failure as its own problem. Startup stays strict and prints them all. A mistake in the top level or in TOML syntax
still stops at once, and one plugin still reports only its first mistake.

## Steps

Pull request 103 is open from the branch these sessions may push to, so step 1 opens its pull request after 103 merges.

1. **Shared `repositories` and `clone_root`**, for everything except agent plans. Includes the starter, README, the guide
   to connecting an agent, and the Configuration section of `CLAUDE.md`, which says the top level holds only `plugins`,
   `refresh_interval`, and `[editor]`. Verify: tests for shared, own, and neither in each reader, a test that the
   starter loads, and `--once` against a file with only the top-level list.
2. **Agent plans from the shared list.** Verify: tests with a checkout with `.apl`, one without, and a missing one, and
   `--setup` naming the two that were left out.
3. **Every plugin's error at once.** Verify: a host test with two failing plugins and one working one, a test that a
   failure does not also report a provider's table as unknown, and the four-round file from the goal in one run.

Each step leaves the tool working and can be released alone.

## Not in scope

- Tables of a plugin that is off still stop `opr` with "unknown section" when they belong to a provider.
- Finding repositories by looking at the clones or at GitHub. `--setup` already names the ones you pushed to recently.
- A setup wizard.

## Risks

- **A top-level key placed after a table belongs to that table in TOML.** `repositories` at the end of the file could be read
  as `[workflows] repositories`, or be refused as unknown. The starter puts both keys at the top and says so.
- **The requests board can grow.** Without sources it lists every open issue, up to 200 for each repository. Someone who
  wants fewer adds a source with a search.
- **`owner/name` does not fit a service with nested groups.** Only GitHub is supported today; a provider that needs more
  keeps its own list.
