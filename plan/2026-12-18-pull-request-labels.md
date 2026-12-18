---
title: Labels on pull requests
status: active
tags: [pull-requests, host, tools]
created: 2026-12-18
updated: 2026-12-18
next_step: Step 2 (change labels) dispatched on pull-request-labels-change.
---
# Labels on pull requests

## Goal

A person sees each pull request's labels on the board, narrows the board by label in the filter
menu, and adds or removes a label with one key. The operator agent and Claude sessions can add
and remove labels through an opr tool, on pull requests inside `agent_tiers`.

No new configuration. Labels come from the repository itself.

## Approach

### Host: facets with several values per row

`plugin.Facet` gets `Values func(row Row) []string`, an alternative to `Value`. A facet sets
exactly one of the two; `validateBoard` (host.go) refuses both or neither, and refuses `Values`
together with `Single`. With `Values`, a row matches when any of its values is selected, and
`OptionsFromRows` collects every value of every row. `Value` facets keep working unchanged.
Saving and restoring the filter needs no change, since it stores selected values.

### Pull request plugin

- `PullRequest.Labels []string`, the names, in the provider's order.
- Provider interface gains:
  - `RepositoryLabels(repository Repository) ([]string, error)`: every label name the
    repository defines, sorted.
  - `ChangeLabels(pullRequest PullRequest, add, remove []string) error`.
- Column `Labels`, MaxWidth 24, between `State` and `Review requested`; names joined with ", ".
- Facet `Labels`, `OptionsFromRows`, `Values` = the pull request's labels, or `"no label"` when
  it has none, so unlabelled pull requests can be shown or hidden too.
- `Row.RepositoryLabels []string`, loaded in `load()` beside team members and remembered for an
  hour per repository. The team member cache is generalized to serve both rather than copied.
  `reload` and `restoreRows` carry the previous row's list forward, like `TeamMembers`.
- Key `L`, label "label", also offered on the diff and description screens (`screenActionKeys`).
  Opens a `plugin.Choice` menu: every repository label in order, plus any label on the pull
  request that the repository list lacks; labels already on it are shown as `✓ name`. Choosing a
  `✓` label removes it, any other adds it. Notice, then `RefreshRow`. When the row has no
  repository labels and no labels of its own, the action's label is empty, so it is not offered.
- `list_pull_requests` reports `labels`.
- Tool `change_labels`, input `{url, add: [], remove: []}`: refuses a pull request outside
  `agent_tiers` (same wording as `enable_auto_merge`), refuses an empty change, and refuses a
  name in `add` that the row's repository labels lack when that list is loaded, naming the
  available labels. Otherwise calls `ChangeLabels` in the result's `Command` and refreshes.

### GitHub provider

- GraphQL `pullRequestNodeFields` gains `labels(first: 20) { nodes { name } }`.
- `RepositoryLabels`: `gh label list -R owner/name --limit 200 --json name --jq .[].name`.
- `ChangeLabels`: `gh pr edit <url> --add-label a,b --remove-label c`, each flag only when its
  list is not empty.

## Steps

1. **Show and filter labels** (branch `pull-request-labels-show`, from main). Host `Values`
   facets with tests in `internal/plugin`; `PullRequest.Labels` from the GraphQL query; the
   `Labels` column and facet; `labels` in `list_pull_requests`. Verify with tests and
   `go run . --once` against a copy of the real configuration, which shows the column.
2. **Change labels** (branch `pull-request-labels-change`, from step 1). Provider
   `RepositoryLabels` and `ChangeLabels`, the generalized cache and `Row.RepositoryLabels`, the
   `L` picker and its screen offer, the `change_labels` tool, README and starter docs for the
   key and the tool. Verify with tests; the picker and tool change real pull requests, so they
   are covered by tests only, not tried on real data.

## Risks

- A facet whose rows carry several values is new to the host. Step 1 lands it with its only
  user, so its matching rule is checked on real rows before anything depends on it.
- The board is already wide. The column is capped at 24 and truncates like the others.
