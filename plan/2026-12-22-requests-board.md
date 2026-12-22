---
title: Requests on the switchboard
status: completed
tags: [requests, operator, agent-sessions]
created: 2026-12-22
updated: 2026-12-22
next_step: Try the Shortcut provider against a real workspace, then merge pull request 95.
---
# Requests on the switchboard

Research: `research/2026-12-22-request-sources-and-cloud-sessions.md`.

## Goal

A request is anything you might start a plan for: a bug, a feature, or a whole project. opr shows requests from
the trackers you use and connects them to what it already has: the event stream, agent plans, agent sessions, pull
requests, and the operator. This version connects things. It does not work through a backlog by itself.

## Approach

### Plugin `requests`

`plugins/requests` owns a Requests tab and neutral types. It reads from any number of providers at once, and one
that fails does not hide the others.

```go
type Request struct {
	ID            string    // as people write it: "acme/storefront#12", "sc-123"
	URL           string    // the row's stable key
	Key           string    // what links work to it: "issue-12", "sc-123"
	KeyRepository string    // the only repository the key means something in; "" when it is unique everywhere
	Repository    string    // "owner/name" where work on it starts
	Branch        string    // the branch name the tracker suggests, or ""
	Title         string
	Body          string
	Type          string    // the tracker's word, such as "bug"; "" when it has none
	Status        string    // the tracker's word
	Labels        []string
	Updated       time.Time
}
```

- **`github_issues`** runs `gh issue list` with the `gh` login.
- **`shortcut`** runs `short api /search/stories` and `short api /workflows` with the login of the community
  `short` program, which works for Shortcut the way `gh api` does for GitHub.

### How things link

Everything links by the key. Something belongs to a request when its name contains the key as a whole word, so
`sc-123-retries` belongs to `sc-123` and `sc-1234` does not. A GitHub issue's key counts only in its own repository.

| What | Looked for in | Shown as |
| --- | --- | --- |
| Pull request | head branch | Pull requests column on the Requests tab |
| Document | file name, tags, linked branches | Plan column, and `P` opens it |
| Session | branch, session name | Session column, `c` messages it |

### Events and the operator

- The board reports `opened`, `closed`, and `status_changed` to the event stream, so they are in the event history.
- They do not wake the operator by default, because anyone can open an issue on a public repository. Removing them
  from `ignored_events` changes that.
- `list_requests` and `read_request` let agents read the board. `start_session` accepts a request.
- `C` sends the operator a message about a request, as on the plans board. The operator starts work on a request only
  when you ask.

### Starting work

`n` on a request asks "plan first" or "build it", then opens a session through the existing `window_command`. The
prompt has the request's text and the branch name to use. A plan is asked to carry the key in its file name, which links it.

### Configuration

```toml
[requests]                                   # read only when "requests" is in plugins
providers = ["github_issues", "shortcut"]    # default ["github_issues"]
clone_root = "~/git"                         # sessions start in <clone_root>/<name>; default "~/git"

[[github_issues.sources]]                    # one or more
repository = "acme/storefront"               # required
search = "label:bug"                         # optional; GitHub search qualifiers

[[shortcut.sources]]                         # one or more
repository = "acme/storefront"               # required; where work on these stories starts
search = "team:storefront !is:done"          # Shortcut search operators; default "!is:done !is:archived"

[[shortcut.sources]]
repository = "acme/billing"
search = "label:billing !is:done"
```

Each source pairs a repository with its own filter, such as a team or a label. Shortcut stories name no repository, so the
source that finds a story also says where work on it starts. A request that several sources find is listed once, under
the first of them.

## Steps

All on `claude/modest-feynman-mucux4`, one commit or more per step.

1. The plugin, both providers, the tab, events, `list_requests`, `read_request`, configuration, and documentation.
   Verify: exact command lines and canned responses for both providers, and `--once`.
2. The links: pull requests, plans, sessions, starting work, and the operator. Verify: one table test of matching, a test for each
   link, and that opr starts with each of the other plugins off.

The date in the failing agent sessions test is fixed first, so that the suite is green.

## Risks

- **Shortcut is untested against a real workspace.** Its fields come from the types in Shortcut's own client library.
  The first `opr --once` with a real login is the check.
- **Links depend on names.** Work that never mentions the key does not link, including a pull request that only says "Fixes #12".
- **Text from strangers.** A public issue's text goes into the prompt of a session you start. The prompt marks it as
  a description, and nothing starts by itself.

## Later, if wanted

An ordered backlog that the operator works through, creating requests from opr, writing status back to the tracker,
and Linear.
