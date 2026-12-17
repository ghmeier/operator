---
title: Plans and their pull requests
status: active
tags: [agent-plans]
created: 2026-12-17
updated: 2026-12-17
next_step: Review plan-branch-changes, the last step, then write the handoff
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

An action on the agent plans board and its document screen opens one view with everything done for the plan.

- The file list has a heading for each part, oldest first, with that part's files beneath it. A part is a pull request, or a linked branch that never had one. Moving past the last file of a part goes on to the next part.
- The view is made of one ordinary diff screen for each part, so comments, pending comments, and layout work as they do today. Only the file list is drawn for all parts together.
- A comment on a pull request's file can be posted to that pull request. A comment on a branch without one can only be handed to an agent session.
- Approving, merging, and checking out stay on the pull request board.
- A file changed in two parts is listed under both. A single net diff is not possible in general, because other work merges in between.
- The diff view belongs to the pull requests plugin. It registers with the host that it can open a set of changes, and agent plans hands the host that set, so neither plugin uses the other's screens. The action is not offered when the pull requests plugin is off.

What a branch without a pull request changed is read from the local checkout with git. Its end is the local branch if it still exists, otherwise the commit apl recorded. Its start is found in this order:

1. For a branch that is not in the default branch: their merge base.
2. For a branch that was fast-forwarded: the default branch's reflog, from the entry `merge <branch>: Fast-forward`. Checked: it holds one entry for each branch merged in this work. The branch name has to match, because a branch that was only just created points at the end of the one merged before it.
3. For a branch merged with a merge commit: the merge base with that commit's first parent.
4. Otherwise the start is unknown, and the heading says so with no files. The reflog is kept for 90 days by default and only on the machine that merged.

## Steps

Each branch is reviewed and merged into `main` locally, without a pull request.

1. Done, on local `main`. Branch `plan-pull-requests`: the lookup and the column.
2. Done, on local `main`. Branch `open-linked-plan`, after `tabs-from-screens` is on `main`: opening the plan from a pull request. The document screen's keys belong to the agent plans board, so the host has to let an action open a screen that belongs to another board without leaving the current tab.
3. Done, on local `main`. Branch `plan-combined-changes`: the combined diff view, for pull requests.
4. Branch `plan-branch-changes`: linked branches without a pull request in the combined view.

## Risks

- The diff screen assumes one pull request with a row on the board. Step 3 first changes it to hold a list of pull requests with a single entry, without changing what a person sees.
- A branch commit that was never pushed has no pull request. The document then shows none for that branch.
