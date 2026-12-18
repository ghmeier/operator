---
title: Labels on pull requests
status: final
tags: [pull-requests, host, tools]
created: 2026-12-18
updated: 2026-12-18
---
# Labels on pull requests

Plan: plan/2026-12-18-pull-request-labels.md (completed). On main as 4f4978a, 849347d, e5bf415, b3ac003.

## What was built

- Host: `plugin.Facet.Values` lets a facet give a row several values. A row matches when any
  of its values is selected. `facetState.valuesOf` in internal/plugin/facets.go is the one place
  that turns a row into values. Validation refuses both or neither of `Value`/`Values`, and
  `Values` with `Single`.
- Pull request board: `PullRequest.Labels` (GraphQL `labels(first: 20)`), a Labels column
  (MaxWidth 24), and a Labels facet with "no label" for unlabelled pull requests.
- `L` key on the board, diff, and description screens: a menu of the repository's labels and
  the pull request's own, applied ones marked "✓ "; picking toggles.
- `change_labels` tool (add/remove lists), held to agent_tiers; `labels` in list_pull_requests.
- Provider: `RepositoryLabels` (`gh label list`, limit 200) and `ChangeLabels` (`gh pr edit`).
  Repository labels load with team members through `loadRememberedLists` and the shared
  `rememberedListCache` (plugins/pullrequests/rememberedlists.go), remembered for an hour.

## Gotchas

- A `Values` facet whose function returns nothing hides that row whenever any option is on.
- A failed repository label load is remembered (empty) for an hour, like team members: `L` is
  hidden for unlabelled pull requests and the tool skips its label name check until then.
- gh splits `--add-label` values on commas, so a label name containing a comma cannot be set.

## Possible next steps

- Label events (added/removed) through `Board.Changes`, if the operator agent should react.
- Label colors in the column, which needs the provider to return them in neutral terms.
