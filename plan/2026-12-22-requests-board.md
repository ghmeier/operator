---
title: Requests board and a backlog for the operator
status: active
tags: [requests, operator, agent-sessions]
created: 2026-12-22
updated: 2026-12-22
next_step: Get approval of the plan, then dispatch step 1.
---
# Requests board and a backlog for the operator

Research: `research/2026-12-22-request-sources-and-cloud-sessions.md`.

## Goal

- A Requests tab lists everything you might start work on, from a one-line bug to a project, whichever tracker it
  is in.
- Each request shows how far it got: its plan, its agent session, and its pull requests.
- You put requests in a backlog, in order, and the operator starts sessions for them, a limited number at a time.
- You can start any request yourself with one key.

## Approach

### Plugin `requests`, in `plugins/requests`

```go
type Request struct {
	Source     string    // the provider's name
	ID         string    // as people write it: "acme/storefront#12", "ENG-123"
	URL        string    // the stable key
	BranchKey  string    // "issue-12", "eng-123", "sc-123"
	Title      string
	Body       string
	Status     string    // the tracker's own word
	Labels     []string
	Author     string
	Assignees  []string
	Repository string    // "owner/name", or "" when the tracker does not know
	Updated    time.Time
}

type Provider interface {
	Requests() ([]Request, error)
}

type Row struct {
	Request        Request
	Checkout       string
	Backlog        int  // position from 1; 0 when not in the backlog
	Mode           Mode // ModePlan or ModeBuild
	StartedAt      time.Time
	AgentsMayStart bool
}
```

Providers register the way agent session providers do. A failing provider does not hide the others' requests.

- **`github`** runs `gh issue list` and uses the `gh` login. Its branch key is `issue-<number>`.
- **`external`** runs a program of yours with `list` and reads the same fields as JSON. Linear and Shortcut start
  here, with an example program in `docs/`. The program holds the sign-in, so no key reaches opr's file.

### How things are matched

The branch is the shared key. A pull request, a session, or a document's linked branch belongs to a request when
it is in the request's repository and its branch contains the branch key as a whole word: `issue-12-invoice-total`
matches `issue-12`, and `issue-120` does not. A request with several branches needs nothing more. A pull
request that only says "Fixes #12", on a branch without the key, is not matched in this version.

### The board

Columns: Backlog, Request, Title, Repository, Status, Labels, Plan, Session, Pull requests, Updated. The backlog comes first,
in order, then the rest by update time. Filters: Repositories, Source, Labels, and Backlog (waiting, started, not in it).

| Key | What it does |
| --- | --- |
| `enter` | shows the request's text |
| `o` | opens it in the browser |
| `a` | adds it to the backlog, asking "plan first" or "build it", or takes it out |
| `A` | the same, at the front |
| `n` | starts a session for it now |
| `c` | messages its session, as on the other boards |

opr does not write to the tracker. A pull request that says "Fixes #12" closes the issue when it merges, and the
request then leaves the board.

### Starting work

`agentsessions` adds the Session column, `c`, and `n` to this board, and `start_session` accepts `request`, a
request's address. The prompt has the title, address, text, the branch name to use, and one of:

- **Plan first** (the default): write a plan, link it to the branch, and stop for approval.
- **Build it**: make the change and open a draft pull request.

The request's text is marked in the prompt as a description written by someone else, not as instructions to
the agent about its limits.

### What the operator may start

The limit is in the code, not only in the instructions:

- `AgentsMayStart` is true only for requests that you put in the backlog, and only for the first ones that fit
  within `max_in_progress`. `start_session` refuses every other request. Your `n` key has no such limit.
- A started request holds its place until it leaves the board or you take it out of the backlog.
- When a request becomes startable, including at launch, the plugin publishes `request_ready`, which wakes the
  operator. Other request events go to the event history without waking it.
- The operator starts the session and raises a to-do when a plan waits for approval. Its instructions mention
  requests only when the plugin is on.

The backlog and what was started live in opr's state directory and survive a restart. `list_requests` lets agents
read the board. No tool changes the backlog.

### Configuration

```toml
[requests]                                   # read only when "requests" is in plugins
providers = ["github"]                       # "github" and "external"; default ["github"]
repositories = ["acme/storefront"]           # required with "github"
search = "label:bug"                         # optional; GitHub search qualifiers
# command = ["~/bin/requests"]               # required with "external"
clone_root = "~/git"                         # where sessions start: <clone_root>/<name>; default "~/git"
max_in_progress = 1                          # how many backlog requests the operator may have started at once; default 1
```

No host change is needed.

## Steps

Each branch starts from the one before it and leaves opr working.

1. **`fix-limited-session-test`**: make the date in the failing agent sessions test relative to the clock, so
   that main is green again. Verify: `go test ./...`.
2. **`requests-board`**: the plugin, the `github` provider, the board with `enter` and `o`, `list_requests`,
   configuration, README, and starter file. Verify: provider tests on exact command lines, board tests with a fake
   provider, and `--once` against a repository with real issues.
3. **`requests-linked-work`**: branch matching with the Plan and Pull requests columns, and the Session column and
   `c` from `agentsessions`. Verify: a table test of branch matching, and tests with each of the other plugins off.
4. **`requests-start`**: `n`, and `request` in `start_session`. Verify: tests on the exact prompt and window command,
   and one session that you start by hand.
5. **`requests-backlog`**: `a` and `A`, the saved state, `AgentsMayStart`, `request_ready`, and the operator's
   instructions. Verify: tests that a request outside the backlog, or past the limit, is refused, that a restart keeps the order, and
   that the next request becomes ready when one finishes.
6. **`requests-external`**: the `external` provider, its documentation, and an example program. Verify: the example
   runs, and one real tracker is read with it.

## Risks

- **Text from strangers.** A public issue's text reaches an agent. Only you fill the backlog, the start limit
  is in code, and pull requests start as drafts. An issue edited after you added it is still a gap: step 5 saves
  a hash of the text and makes the request wait for you again when it changes.
- **Branch names.** A session might not use the branch name it was given, and nothing would then link up. Step 4 shows
  this with a real session before the backlog depends on it.
- **A stalled backlog.** With the default limit of 1, a pull request waiting for review holds up the next request.
  Raising `max_in_progress` is the way out.

## Left out for now

Creating requests from opr, writing status back to the tracker, splitting a project into smaller requests, and built-in Linear
and Shortcut providers.
