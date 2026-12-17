---
title: Plans and their pull requests
status: active
tags: [agent-plans]
created: 2026-12-17
updated: 2026-12-17
next_step: Review open-linked-plan; ask the user whether the combined diff covers branches without a pull request
---

# Plans and their pull requests

## Goal

- The agent plans board shows the pull requests that implement each document, and whether each one is open or merged.
- The plan behind a pull request opens from the pull request board.
- All the changes made for a plan can be read in one diff view, across its pull requests.

## Approach

### Finding the pull requests

apl records the last commit of every branch linked to a document. GitHub says which pull requests contain a commit, and still does after a squash merge and after the branch is deleted. Checked for pull requests 70, 74, and 75.

- `listDocs` reads each link's commit as well as its branch.
- The agent plans `Provider` gets a method from commits to pull requests. The GitHub provider asks for many commits in one GraphQL query. A merged result never changes, so it is remembered; open ones are asked for again on refresh.
- The Pull requests column shows these, merged ones dimmed. Numbers found in the text are shown only for a document with no links, because a plan also mentions pull requests it does not implement.

### Opening the plan from a pull request

An action on the pull request board, shown only when a document is linked. It opens the document screen, after a choice when there are several.

### Reading a plan's changes together

- An action on the agent plans board and its document screen opens one diff view with the files of every linked pull request, merged or open, oldest first, under a heading for each pull request.
- A comment goes to the pull request the file is listed under. Approving and merging stay on the pull request board.
- A file changed by two pull requests is listed under both. A single net diff is not possible in general, because other work merges in between.
- The diff view belongs to the pull requests plugin. Agent plans hands the host a value of an exported pull request type, and the host passes it to the plugin that registered for it, so neither plugin uses the other's screens.

## Steps

Each branch is reviewed and merged into `main` locally, without a pull request.

1. Done, on local `main`. Branch `plan-pull-requests`: the lookup and the column.
2. Branch `open-linked-plan`, after `tabs-from-screens` is on `main`: opening the plan from a pull request. The document screen's keys belong to the agent plans board, so the host has to let an action open a screen that belongs to another board without leaving the current tab.
3. Branch `plan-combined-changes`: the combined diff view.

## Risks

- The diff screen assumes one pull request with a row on the board. Step 3 first changes it to hold a list of pull requests with a single entry, without changing what a person sees.
- A branch commit that was never pushed has no pull request. The document then shows none for that branch.
