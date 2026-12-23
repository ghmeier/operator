# operator

A terminal board for the work you are waiting on, built from plugins. The first board lists
open pull requests across the repositories you configure. It shows each one's review state,
CI status, lines changed, and requested reviewers, and lets you read diffs, comment, and act
on them without leaving the terminal. Each repository lists up to 100 open pull requests, the
most recently updated.

## Install

With [Homebrew](https://brew.sh), on macOS or Linux:

```
brew install --cask ghmeier/tap/opr
opr --init           # writes a starter configuration file to edit
```

This also installs [`gh`](https://cli.github.com), which the GitHub provider uses. Sign in
once with `gh auth login`. The `v` key also needs [worktrunk](https://worktrunk.dev) (`wt`);
everything else works without it.

Without Homebrew, download the archive for your machine from the
[releases page](https://github.com/ghmeier/operator/releases), put `opr` on your `PATH`, and
install `gh` yourself.

## Upgrading from prs

Quit any `prs` that is still running, then install the `opr` cask beside it:

```
brew install --cask ghmeier/tap/opr
```

`opr` moves a `prs` setup the first time you run it, in an interactive start, `--setup`, or
`--init`. It moves your configuration directory, your state directory (events history, feed
state, board cache, and to-dos), and renames the state files that depend on the configuration
path. It rewrites `[watcher]` as `[operator]` in the configuration file, keeping the original
beside it as `config.toml.before-opr`, and prints what it moved. `PRS_CONFIG` is no longer read;
set `OPR_CONFIG` instead.

If `[mcp] address` is set, register the server under its new name:

```
claude mcp remove prs --scope user
claude mcp add --transport http --scope user opr http://<address>/mcp
```

Once `opr` has moved your setup, remove the old cask:

```
brew uninstall --cask prs
```

## Setting up

Run `opr --setup` after installing and after every upgrade. It writes the starter configuration file
when there is none, checks the file and what the enabled plugins need from the machine and your
accounts, such as a signed-in gh, readable repositories, clones, and claude, and says what to fix.
It lists the plugins that are off with what each needs, suggests the ones this machine is ready for,
and exits with status 1 when it finds a problem. It changes nothing else: you or an agent edit the
file. To hand the job to an agent: "Run opr --setup, fix every problem it reports by editing the
configuration file it names, consult opr --reference for settings, and run it again until it reports
no problems."

## Configuration

`opr` reads a TOML file. Run `opr --init` to write a commented starter file and print its
path; it will not overwrite an existing file. The file is found at, in order: the
`--config <path>` flag, `$OPR_CONFIG`, `$XDG_CONFIG_HOME/opr/config.toml`, and
`~/.config/opr/config.toml`.

```toml
plugins = ["pull_requests"]        # the plugins to enable, in order; default ["pull_requests"]
refresh_interval = "3m"            # a Go duration, at least 1s; default 3m
images = "auto"                    # "auto" or "off"; default "auto"

[editor]
name = "VS Code"                   # shown in the help line; default "VS Code"
command = "code"                   # default "code"; a string is one executable, spaces included
# command = ["code", "--reuse-window"]   # or a list: the executable, then its arguments
# text_command = ["kitty", "@", "launch", "--type=window", "--location=vsplit", "--cwd=current", "--wait-for-child-to-exit", "nvim"]

[pull_requests]
provider = "github"                # only "github" is supported; default "github"
clone_root = "~/git"               # default "~/git"; a clone lives at <clone_root>/<name>
order = ["my_drafts", "my_awaiting_review", "my_reviewed", "review_requested", "others", "others_drafts"]   # default []
agent_tiers = ["my_drafts", "my_awaiting_review", "my_reviewed"]   # the default; the tiers agents may change
columns = ["#", "Title", "State", "Review requested", "Updated"]   # default: every column; see below
filters = ["Repositories", "Labels"]   # default: every filter in the line above the board; see below

[github]                           # the settings of the provider named above
repositories = ["acme/storefront", "acme/billing"]   # required; owners may differ
review_team = "engineering"        # optional
search = "author:@me"              # optional; GitHub search qualifiers that narrow the open pull requests listed
ignored_statuses = ["approvals"]   # default []; commit statuses the CI marks leave out

[agent_plans]                      # read only when "agent_plans" is in plugins
repositories = ["~/git/storefront", "~/git/billing"]   # required; checkouts that contain a .apl directory
# documents = "external"           # "apl" or "external"; default "apl"
# command = ["~/bin/agents", "docs"]   # with "external": the program that lists the documents; required
provider = "github"                # only "github" is supported; default "github"

[agent_sessions]                   # read only when "agent_sessions" is in plugins; every key is optional
providers = ["claude", "codex"]    # sessions come from each listed provider; "claude", "codex", and "external" are supported; default every supported provider that is installed
# command = ["~/bin/agents"]       # the program behind the "external" provider; setting it adds that provider to the default list
mark = "🤖"                        # what marks a row that has a session; "" leaves only ⚡ and ❗; default "🤖"
relay_model = "haiku"              # the model that relays a message to a session; default "haiku"
# chat = true                      # make "c" open a live chat with sessions of a provider that can follow a conversation; default false
# window_command = ["kitty", "@", "launch", "--type=tab", "--cwd={directory}", "/bin/zsh", "-lic", "exec \"$@\"", "zsh"]   # opens a window for start_session; default off

[operator]                         # read only when "operator" is in plugins; needs [mcp] address
provider = "claude"                # "claude" or "codex", or a list such as ["claude", "codex"] that is tried in order; default "claude"
model = "sonnet"                   # the model that runs each turn, for every provider; default is each provider's own ("sonnet" for claude)
effort = ""                        # low, medium, high, xhigh or max; default "", which passes no flag
max_turns_per_hour = 30            # default 30, at least 1
tiers = ["my_drafts", "my_awaiting_review", "my_reviewed"]   # the operator agent's scope; this is the default
ignored_events = [                 # events that never wake it; this is the default
  { board = "pull_requests", kind = "opened" },
  { board = "pull_requests", kind = "left" },
  { board = "pull_requests", kind = "closed" },
  { board = "requests", kind = "opened" },
  { board = "requests", kind = "closed" },
  { board = "requests", kind = "status_changed" },
]
instructions_file = ""             # more instructions, read again every turn; default ""
instructions = ""                  # added to the operator agent's own instructions; default ""

[events]                           # read only when "events" is in plugins; every key is optional
database = ""                      # default "", which is $XDG_STATE_HOME/opr/events.db or ~/.local/state/opr/events.db
keep_days = 30                     # events older than this are deleted when the history is first used and once a day after; 0 keeps them forever

[workflows]                        # read only when "workflows" is in plugins
repositories = ["acme/storefront", "acme/billing"]   # required; owner/name

[requests]                         # read only when "requests" is in plugins; every key is optional
providers = ["github_issues", "shortcut"]   # "github_issues" and "shortcut" are supported; default ["github_issues"]
clone_root = "~/git"               # work on a request starts in <clone_root>/<name>; default "~/git"

# A provider's tables are read only while "requests" is in plugins and the provider is in providers.
# Otherwise remove them or leave them commented out, or opr stops with "unknown section".
# [[github_issues.sources]]        # one or more for the "github_issues" provider
# repository = "acme/storefront"   # required; owner/name
# search = "label:bug"             # optional; GitHub search qualifiers that narrow the open issues listed

# [[shortcut.sources]]             # one or more for the "shortcut" provider
# repository = "acme/storefront"   # required; where work on these stories starts
# search = "team:storefront !is:done"   # Shortcut search operators; default "!is:done !is:archived"

# [[shortcut.sources]]
# repository = "acme/billing"
# search = "label:billing !is:done"

[mcp]                              # optional; see "Tools for agents"
address = "127.0.0.1:7341"         # a loopback host and a port; default "", which serves nothing
```

The repositories and the review team belong to the provider, so they live in the table named
after it. Without `review_team`, the `t` key is disabled and no team is highlighted or counted
as waiting on you.

Every board takes two optional keys in its own table: `[pull_requests]`, `[agent_plans]`,
`[events]`, `[operator]` (for its to-do board), `[requests]`, and each `[[workflows.sections]]` entry. `columns`
lists the headers of the columns to draw, in that order; left out, every column is drawn. A
column that another plugin adds, such as `Plan` from `agent_plans`, can be listed, but one whose
plugin is switched off cannot, and neither can a column that is drawn inside another, such as
the agent session mark inside `State`; that one is drawn whenever the column it belongs to is.
`filters` lists the titles of the filters to show in the line above the board, in their usual order;
left out, all are shown. The filter menu (`f`) always lists every filter, and unlisted columns still
load their data, so events and agent tools are unaffected. An empty list, a name the board does not
have, and a name listed twice are reported at startup with the table, the key, and the names that
are allowed.

A path in the file, which is `clone_root`, an `[agent_plans]` repository, `[operator] instructions_file`,
and `[events] database`, may start with `~` for your home directory. A relative one is from the
directory of the configuration file, not the directory `opr` was started in.

By default, writing a comment, a review, or a description hands the whole terminal to `$VISUAL` or
`$EDITOR`. Set `text_command` to run a command beside operator instead, so the diff stays visible and
usable while you write. The file's path is added as the last argument, and operator reads the file when
the command exits. With kitty, the example above opens a split next to operator. Turn on remote control
over a socket in `kitty.conf` and restart kitty:

```
allow_remote_control socket-only
listen_on unix:/tmp/kitty
```

Use a socket rather than `allow_remote_control yes` alone: without one, `kitty @` talks to kitty
through the terminal that operator is reading keys from. `--location=vsplit` splits only in kitty's
Splits layout (`enabled_layouts splits`). Other terminals can use a wrapper script that opens a
pane and waits for the editor to exit.

Images in pull request descriptions, comments, and agent plan documents are drawn inside the text
in kitty and ghostty, when `images` is `"auto"` and the terminal can read operator's files, which
rules out tmux and ssh sessions. In every other terminal, and with `images = "off"`, an image shows
as its alt text and address. Only GitHub attachments and images beside a plan document are fetched;
an image hosted anywhere else stays a link, because an image on another host would tell its owner
that the description was read. Downloaded images are cached in the user cache directory under `opr/images`
for 30 days.

A mistake in the file, such as an unknown key or a repository not written as `owner/name`,
is reported at startup with the file, the table, and the key.

## Use

```
opr                    # interactive board
opr --once             # print every board and exit
opr --bots             # start on bot-authored pull requests, for this run only
opr --repo storefront  # start with only this repository selected, as a name or owner/name (repeatable), for this run only
opr --config <path>    # use a configuration file at this path
opr --init             # write a starter configuration file
opr --setup            # check the configuration and the machine; exits 1 on a problem
opr --reference        # print the commented starter, which shows every setting
opr --version          # print the version
```

The State column uses these marks:

| Mark | Meaning |
| --- | --- |
| 📝 | Draft |
| 🚢 | GitHub says it can merge. Replaces ✅ and 🟢. |
| ✅ | Approved |
| ❌ | Changes requested |
| ✋ | Someone else's pull request with a review requested from you or the team |
| ♻️ | In the merge queue |
| ⏩ | Auto-merge enabled |
| 💥 | Merge conflicts with the base branch |
| ⏫ | Behind the base branch |
| 🟢 / 🔴 / 🟡 | CI passing / failing / running |
| ☐ | The operator agent raised a to-do about it. Needs `operator`. |

The board's Branch column shows each pull request's head branch, and the Base column the branch it merges into.

The CI marks count every check and commit status. List a commit status in `ignored_statuses` to leave it out, such as one that stays pending until someone reviews. It covers commit statuses, not check runs.

By default the board lists pull requests by last update. `order` arranges it by tiers instead, from first to last, and a pull request goes in the first listed tier that fits it. One that fits none of the listed tiers comes last, and within a tier the order is by last update. An unknown or repeated name is an error.

| Tier | Pull requests it holds |
| --- | --- |
| `my_drafts` | Yours, still a draft |
| `my_awaiting_review` | Yours, ready, with no approval or requested changes yet |
| `my_reviewed` | Yours, ready, approved or with changes requested |
| `review_requested` | Someone else's, ready, with a review requested from anyone |
| `others` | Someone else's, ready (after `review_requested`, only those without a request) |
| `others_drafts` | Someone else's, still a draft |

Whatever the order, a pull request stacked on another one (its base branch is the other's head branch) is listed below its parent and indented in the Title column. Lines connect the pull requests that share a parent when at least one of them has others stacked on it. A stack is placed by the most recent update to any pull request in it. With `agent_plans` on, pull requests linked to the same document are kept together within their tier.

Board keys:

| Key | Action |
| --- | --- |
| `enter` | Diff view |
| `p` | Read or edit the description |
| `o` | Open in the browser |
| `v` | Check out the branch with `wt switch` and open it, with its changed files, in the configured editor |
| `d` | Mark a draft ready for review, or convert a ready pull request back to draft; the help line shows which |
| `t` | Request review: opens a list of the review team and its members, which you narrow by typing and pick with enter. The team is left out once it is requested, and so are the author and anyone already requested. A draft is marked ready for review first. Hidden when nobody is left to ask |
| `L` | Add or remove a label: opens a list of the repository's labels and the pull request's own, with the applied ones marked, which you narrow by typing; enter on an unmarked label adds it and on a marked one removes it. Hidden when there are no labels to offer |
| `m` | Merge now (squash, after a confirmation, key `m`), or enable or disable auto-merge (squash, key `a`). A draft is marked ready for review first |
| `x` | Close without merging, after a confirmation. The branch is kept |
| `a` | Review: approve (`a`), request changes (`r`), or comment (`c`), written in your editor. It submits the pending comments you have collected in the diff view, after a confirmation, and the help line shows how many are pending. On your own pull request only a comment review is offered |
| `f` | Filter by repository, people or bots, and label (a pull request with none has "no label"): `j`/`k` move, `space` toggles, `1` to `9` toggle the first nine options, `b` switches people and bots |
| `tab` / `shift+tab` | Switch tabs, when plugins add more than one; the tab bar also stays on screen above a diff, a document, or a form, and each tab remembers what it has open |
| `1` to `9` | Go to that tab, as numbered in the tab bar; a screen that is taking typed text gets digits itself, and `tab` still switches |
| `←` / `→` or `h` / `l` | Move between the boards that share a tab, such as the workflow sections |
| `r` | Refresh (also on the configured interval, every 3 minutes by default) |
| `q` | Quit |

Clicking a row selects it, and the mouse wheel moves the cursor. Columns whose values vary in
length, such as branches, reviewers, and tags, are cut short. The State column is always shown whole: in a
narrow window the other columns give way to it.

Copying works the same way everywhere. Drag the mouse over lines of a screen (the diff, description,
document, and run screens) to highlight them and copy them when you let go; the highlight stays
until the next key or click. Double-click a line of a screen, or a cell of a board, to copy just
that; a cell is copied in full, including text its column cuts short. A click without a drag copies
nothing, and board rows cannot be dragged over. While the app has the mouse, the terminal's own
selection is usually still available by holding shift (option in iTerm2), though that varies by
terminal and it spans the whole screen.

Diff view keys:

| Key | Action |
| --- | --- |
| `j` / `k` | Previous / next file |
| `←` / `→` | Choose the old or new side of a split row for the comment; shown only while the file is split |
| `↑` / `↓`, mouse wheel | Move the line cursor by a line |
| `pgup` / `pgdn`, `b` / `space` | Move the line cursor by a page |
| `s` | Toggle split and unified layouts; a file that was added or deleted opens unified, and the key changes only that file |
| `c` | Write a comment in your editor on the line under the cursor, then choose where it goes: post it now (`p`), add it to the pending review (`r`), or, when the agent sessions plugin finds a session working on the pull request, send it to that session (`s`) or, when the operator plugin is on, to the operator agent (`w`). Esc keeps the text for the next `c` on that line. Each file starts with a dim "whole file" row; `c` on it comments on the file as a whole, with the same choice as on a line, and comments already on the file show under that row. On a posted thread it replies, with the same choice minus the review (a reply is posted at once when nothing else is offered), and on a pending comment it edits it (saving nothing removes it) |
| `d` | Mark a draft ready for review, or convert a ready pull request back to draft; the help line shows which |
| `t` | Request review from the team or one of its members, as on the board; hidden when nobody is left to ask |
| `L` | Add or remove a label, as on the board; hidden when there are no labels to offer |
| `m` | Merge now (squash, after a confirmation, key `m`), or enable or disable auto-merge (squash, key `a`). A draft is marked ready for review first |
| `x` | Close without merging, after a confirmation. The branch is kept |
| `a` | Review: approve (`a`), request changes (`r`), or comment (`c`), written in your editor. It submits the pending comments you have collected in the diff view, after a confirmation, and the help line shows how many are pending. On your own pull request only a comment review is offered |
| `esc` / `q` | Back; asks first when comments are still pending, which stay pending if you go back |

In the diff view, dragging over lines (or double-clicking one) copies their code, without the
markers and line numbers, from the side of a split row where the drag started. Clicking a line
moves the cursor to it, and clicking a file in the list shows that file.

Pending comments are kept in memory, so they are lost when `opr` quits. They are posted together when
you submit a review with `a`.

The description view shows the description, then the pull request's conversation under a "Comments"
heading: the comments on the pull request and the text of submitted reviews, oldest first, each
headed by its author and age (and "approved", "requested changes", or "reviewed" for a review). The
comments load in the background, so the description appears without waiting for them. Line comments
are shown in the diff view instead.

Description view keys:

| Key | Action |
| --- | --- |
| `j` / `k` | Select the next or previous comment, and scroll to it; `k` from the first comment selects none. Scrolling with the arrow keys, the mouse wheel, `space`, `b`, `home`, or `end` does not change the selection |
| `↑` / `↓`, `pgup` / `pgdn`, `space` / `b` | Scroll by a line or a page; `home` and `end` go to the ends, and the status line shows which lines are on screen |
| `c` | Write a comment on the conversation in your editor. With a comment selected it is a reply: the editor opens with `@author` and the start of that comment quoted, as the quote reply on github.com does. A conversation has no threads, so the reply is a new comment. Saving asks where it goes: post it to the pull request, or hand it to another plugin's action when one is offered, such as sending it to the operator agent (`w`) when the operator plugin is on. Escaping that question keeps the text for the next `c` on the same comment |
| `e` | Edit the title and the description in your editor: the title on the first line, a blank line, then the description. Saving changes either or both; an empty title is refused. Comments are not part of what you edit |
| `d` | Mark a draft ready for review, or convert a ready pull request back to draft; the help line shows which |
| `t` | Request review from the team or one of its members, as on the board; hidden when nobody is left to ask |
| `L` | Add or remove a label, as on the board; hidden when there are no labels to offer |
| `m` | Merge now (squash, after a confirmation, key `m`), or enable or disable auto-merge (squash, key `a`). A draft is marked ready for review first |
| `x` | Close without merging, after a confirmation. The branch is kept |
| `a` | Review: approve (`a`), request changes (`r`), or comment (`c`), written in your editor. It submits the pending comments you have collected in the diff view, after a confirmation, and the help line shows how many are pending. On your own pull request only a comment review is offered |
| `esc` | Back |

## Requests

The `requests` plugin adds a tab of requests: anything you might start a plan for, such as a bug, a feature, or a
whole project, read from the trackers you use. It is off until you add `"requests"` to `plugins`. The most recently
updated come first, and the filter menu (`f`) narrows by repository, type, status, and label.

| Key | Action |
| --- | --- |
| `enter` | Read the request: its title, status, address, and description |
| `o` | Open it in the browser |
| `P` | With `agent_plans` on, open the request's document on the agent plans tab. With several it asks which |
| `c` | With `agent_sessions` on, write a message about the request to the session working on it |
| `s` | Open that session's page, when its provider knows one |
| `n` | Start a session for a request that has none (see below) |
| `C` | With `operator` on, message the operator agent about the request |

A piece of work belongs to a request when its name contains the request's key, `sc-123` for a Shortcut story or
`issue-12` for a GitHub issue, as a whole word and in any case: `sc-123-retries` belongs to `sc-123`, and
`sc-1234-retries` does not. An issue's key counts only in the issue's own repository. When `pull_requests` is on,
the `Pull requests` column lists the open pull requests whose head branch belongs to the request. When
`agent_plans` is on, the `Plan` column shows the title of the most recently updated document whose file name,
title, tags, or linked branches belong to the request, in any of the checkouts, and `+N` when more do. A document
whose text mentions the request also counts, after those: by its ID, its key, or its address, or as `#12` for an
issue of the document's own repository. When `agent_sessions` is on, the `Session` column marks a request that a
live session's branch or name belongs to, with the same marks as on the other boards.

`n` asks what the new session is to do: plan it (`p`) or build it (`b`). It needs `[agent_sessions]
window_command` and a provider that can start sessions. The session opens in `<clone_root>/<repository name>`,
named `<repository>-<key>`, and its prompt gives the request's ID and address, the branch to work on (the one the
tracker suggests, when it holds only letters, digits, and `.`, `_`, `/`, or `-`, and otherwise any name that holds
the key), and the request's title and description, marked as text from whoever filed it, with the description cut
at 20000 characters. A plan is asked to carry the key in its file name. Agents do the same with
`start_session` and the request's address. A request alone never starts work: a session opens only when you press
`n` or an agent calls `start_session`, and the operator agent is told to do that only when you ask.

`[requests] providers` names where they come from. Each provider lists one or more sources, and each source is a
repository with its own search, usually a Shortcut team or a label. A request that several sources find is listed
once, under the first of them in the file. A source that fails does not hide the others, and while `opr` keeps
running its requests stay as they were last read. After a restart they are missing until the source answers.

A provider's tables, such as `[[shortcut.sources]]`, must be removed or commented out while `requests` is off or
the provider is not in `providers`, or `opr` stops with "unknown section".

- `github_issues` lists up to 200 open issues for each source, with your `gh` login.
- `shortcut` lists up to 250 stories for each source. It needs the `short` program: run
  `npm install -g @shortcut-cli/shortcut-cli`, then `short install`. Work on a story starts in its source's
  repository.

The board reports `opened`, `closed` (closed, or no longer matching the search or within the limit), and
`status_changed` under the board name `requests`. They do not wake the operator agent by default, because anyone
can open an issue on a public repository; take them out of `[operator] ignored_events` if you want that.

## Agent plans

The `agent_plans` plugin adds a board of the `apl` documents (plans, research notes, and handoffs)
in your local checkouts, newest first, with the pull requests of each document, its
tags, and its author (whoever first added it to the docs branch, read with git from the checkout's
`.apl` directory; blank when git cannot say). The author is shown as the account the pull request
board shows, which the `github` provider looks up with `gh` from the checkout's `origin` remote,
once per author until `opr` restarts; an author GitHub cannot match, or any author when the lookup
fails, shows the name git records. It needs `apl` on your `PATH` (or [a program of your own](#documents-from-another-program)) and is off until you add
`"agent_plans"` to `plugins`. Each entry of `repositories` must be a directory with a `.apl`
directory inside, and two entries cannot have the same directory name, because the name is how the
board tells repositories apart. The filter menu (`f`) narrows by repository, type, and status; it
starts on plans only. `enter` reads the selected document as rendered markdown (front matter left
out), and `v` opens its file in your configured editor, from the board or from the document. `s`
changes the selected document's status, from the board or from the document: it asks in the status
line which of the statuses its type allows to set (press the key shown, the first free letter of the status such as `d` for draft, or `esc` to
cancel) and runs
`apl set <document> --status <status>` in the document's checkout. That needs apl 0.9.0 or later;
the rest of the board works with older versions. On a terminal at least 100 columns wide the
document also shows its notes, the newest first, in a panel on the right (`apl log <document> -m
"…"` records one, which needs apl 0.11.0 or later); the wheel over the panel scrolls the notes.
The `Pull requests` column lists the pull requests that contain the last commit recorded for each
branch linked with `apl link`, found with `gh` through the `github` provider even after a squash
merge or after the branch is deleted. It shows up to three, newest first, with merged ones dimmed and
`+N` for the rest. Pull requests stacked on top of the branch and ones closed without merging are
left out. The rows appear first and the column fills in when GitHub answers; until then, and for a
document without links, it shows the pull request numbers the document's text mentions. A pull
request that merged is not asked about again until `opr` restarts.
When `pull_requests` is on too, its board gets a `Plan` column with the title of the document
linked to each pull request's branch with `apl link <document> --branch <name>`, and `+N` when
more documents are linked. `P` on a pull request goes to the agent plans tab with that document
open; the pull requests tab stays where it was. With several documents linked it asks which.
When `requests` is on, its board gets the same column and key for the documents that name or mention a request
(see [Requests](#requests)). The agent plans board then has a `Requests` column with the requests each document is
linked to, and `+N` beyond two, and `R` opens the request on the requests tab, asking which when there are several.
Both sides are worked out when the requests load, so a link in a document you just wrote shows after their next
refresh.

When `pull_requests` is on too, `d` on a document with at least one pull request, from the board or
from the document, opens one diff view with the changes of all of them, so a whole plan can be read
in one go. The file list has a heading for each pull request, oldest first, with its files beneath
it; `j` and `k` move over the files and go on from the last file of one pull request to the first of
the next, and clicking a file or a heading selects it. A file changed by two pull requests is listed
under both. Every diff loads at once, and one that fails shows its error under its heading while the
others stay readable. The view has the diff view's keys for moving, `s`, `c`, and `o`, which opens
the pull request under the cursor in the browser; approving, merging, and checking out stay on the
pull request board. `c` asks where the comment goes as it does there, except that it cannot be added
to a review, which is submitted from the pull request board. `esc` closes the view.

The view also shows, after the pull requests, the linked branches that never had a pull request. Each
is headed by its name and `no pull request`, and the one with the oldest last commit comes first. They
are read from the local checkout with `git`, and the default branch is left out. A branch that was
merged shows what the merge brought in. A branch that was fast-forwarded into the default branch
shows its changes only on the machine that merged it, and only while `git` still keeps the default
branch's reflog; elsewhere its heading says that `git` no longer knows where it started. `c` on such a
file can only message an agent session, and `o` does nothing there.

When `agent_sessions` is on too, a document that a live agent session has mentioned gets a 🤖 at the
end of its Status column, and `c` messages that session, from the board or from the document. When
`operator` is on too, `C` writes the same message and queues it for the operator agent instead, from the
board or from the document. A comment written in the changes view can also be sent to a session working
on the document.

### Documents from another program

If your documents are not kept by `apl`, set `documents = "external"` and name a program that lists them:

```toml
[agent_plans]
repositories = ["~/git/storefront"]
documents = "external"
command = ["~/bin/agents", "docs"]
```

`opr` runs the program in each of `repositories`, which then need no `.apl` directory, with the arguments it
gives `apl`:

| Arguments | What the program does |
| --- | --- |
| `ls --json` | Prints the repository's documents. |
| `types --json` | Prints the statuses each type of document can have. |
| `log <file> --json -n <count>` | Prints the newest notes about a document. |
| `set <file> --status <status>` | Changes a document's status. |

`ls` prints an object like this one. Each entry is what `apl` prints, plus `path`, the absolute path where `opr`
reads the text, and `author`, which is shown in place of the one git records. `"pinned": true` in `meta` keeps the
document first and marks its title with 📌:

```json
{"files": [{
  "file": "plan/sign-in.md",
  "path": "/home/alice/.cache/agents/sign-in.md",
  "type": "plan",
  "meta": {"title": "Plan the sign-in form", "status": "active", "tags": ["auth"], "updated": "2026-12-11", "author": "Sign-in agent"},
  "links": [{"branch": "feature/sign-in", "commit": "4f2a9c1"}]
}]}
```

`types` prints `{"types": [{"name": "plan", "statuses": ["draft", "active"]}]}`, and `log` prints
`{"entries": [{"hash": "1", "date": "2026-12-11T09:00:00Z", "author": "Sign-in agent", "doc": "plan/sign-in.md", "text": "Started."}]}`.
Without a `path`, `opr` reads a document at its `file` within the repository. Authors are not looked up in git, because
there is no documents directory to read. A program that cannot change a status can exit with an error on
`set`, and `opr` then says so. When the program exits with an error, `opr` shows what it printed to standard error.

## Agent sessions

The `agent_sessions` plugin finds the live Claude Code sessions (the ones `claude agents` lists) and
the Codex sessions that are working on each pull request, and sends them a message. It is off until you
add `"agent_sessions"` to `plugins`, it needs `claude` or `codex` on your `PATH` and logged in, and it adds to the
pull request board when `pull_requests` is on, to the plans board when `agent_plans` is on, and to the requests
board when `requests` is on (see [Requests](#requests)).

`providers` lists the tools whose sessions show, in order. A message goes to the provider that runs
its session, `start_session` starts one with the first provider that can start sessions, or the one it names, and `list_sessions` reports
each session's provider. When one provider fails to list its sessions, the others still show. Leave
`providers` out to use every supported provider whose program is on your `PATH`, or `claude` when
none is. `provider = "claude"` still works as a list of one; setting both keys is an error. `external` is
a program of your own; see [Sessions from another agent](#sessions-from-another-agent).

Codex sessions come from the rollout files that Codex writes under `$CODEX_HOME/sessions` (`~/.codex`
when it is not set): a session shows when its file changed in the last 24 hours and it was started from
the terminal or the editor extension. Threads that `codex exec` runs, which include the operator
agent's own, and the threads of subagents and reviews are left out. A session is named by its Codex
thread name, or its id when it has none, and it is busy while a turn is open in a file that changed in the
last 10 minutes. Codex has no blocked state. A message to a Codex session runs `codex queue`, which only
queues it: it arrives when that session is next open in a terminal, so the board says `Queued for <name>`
and not that it was sent. Codex cannot name a session when it starts, so a session started by
`start_session` shows under its thread name or id, not the name `opr` chose.

A pull request with one or more matching sessions gets a 🤖 at the end of its State column, followed by
⚡ when the latest session is busy and ❗ when it is blocked, waiting for you. Set `mark` to show something
else in place of the 🤖; with `mark = ""`, only the ⚡ and ❗ are shown. A
session that stopped because it reached its usage limit shows ⛔ in place of the ⚡ or ❗ until the limit resets (see
[Usage limits](#usage-limits-and-handing-off-a-session)). A
session matches a pull request when it has mentioned the pull request's address (operator reads the last
2 MiB of the session's transcript under `~/.claude/projects`, or of its Codex rollout file), or when it is on the pull request's
head branch in a checkout of the same repository. A session in a worktree counts as a session of the
main checkout. On the plans board, a document is marked when a session in a checkout of the same
repository has mentioned its `.apl` path; `c` there names the document, its file, its repository,
and its status.

`c` writes a message about the selected pull request in your editor, opened on a few lines naming
the pull request, its address, and its branch, and sends what you save to the session. With several
matching sessions it asks which one first. Saving the text unchanged sends nothing. Claude Code has
no command to send a message, so operator runs a one-shot `claude -p` that can only call `SendMessage`,
on the model `relay_model`, which takes a few seconds. A session is addressed by its name, so a send
fails when two live sessions share one; rename one with `/rename`.

When the `[mcp] address` tool server is on, agents can also start a session with the `start_session`
tool, for a pull request, a request, a document, or a repository, when no live session works on it. It opens
a new terminal tab in the checkout running an interactive session of the first provider that can start one, or of the one the optional `provider` input names (an unknown name, or one that cannot start sessions, is refused with the names that can), with the agent's prompt and
a line saying how to answer `opr`. A pull request (`pull_request`, its address) uses its checkout
(`<clone_root>/<repository name>`) and the session name `<repository>-<number>`. A document
(`repository` and `file`, as the agent plans board names them) uses the checkout that holds it and
the name `<repository>-<file name without .md>`. A request (`request`, its address) uses
`[requests] clone_root` and the name `<repository>-<key>`, and its prompt also carries the branch to work on,
the title, and the description. A repository alone uses the checkout of any pull request, document, or request of that
repository on the boards, and the name `<repository>-<month day>-<hour minute>`;
an unknown repository is refused with the names the boards have. Only pull requests are limited to
`agent_tiers`.
Opening windows depends on your terminal, so it is off until you set `window_command`: the command
that opens a window or tab. `opr` adds the session's command line at the end and replaces
`{directory}` in any argument with the checkout. The command must return once the window or tab is
open, as kitty's remote launch does, and not run until the session ends: `opr` stops a command that has
not returned after two minutes. For kitty, which needs remote control enabled in
`kitty.conf` (`allow_remote_control socket-only` with `listen_on`, as described under the editor
above):

```toml
[agent_sessions]
window_command = ["kitty", "@", "launch", "--type=tab", "--cwd={directory}", "/bin/zsh", "-lic", "exec \"$@\"", "zsh"]
```

kitty runs a launched command with its own environment, not your shell's, so a kitty started from
the Dock gives the session only the system `PATH`, and tools such as `gh` are not found. The last
four arguments run the session through your login shell, which reads your shell's startup files
first; use your own shell in place of `/bin/zsh`.

The tool refuses a pull request outside `[pull_requests] agent_tiers`, a pull request that a live
session already works on, and a second start for the same pull request within 10 minutes, because a
new session takes a while to show in the list. The last two hold for a request too.

### Messages through agent-session

[`agent-session`](https://github.com/ghmeier/agent-session) is a separate program that lets agent sessions message each
other. It is optional, and there is nothing to configure: when its command, `ase`, is on your `PATH`, `opr` uses it for
messages, and without it everything works as described above.

- A message to a session that has its plugin goes straight there, without the one-shot `claude -p`, and two sessions
  may share a name. Any other session still gets the message the usual way.
- A session answers with the `ase` command in place of the `reply` tool, so it does not need the `opr` server.
  An answer becomes a `session_reply` event within a few seconds. One that arrives while `opr` is closed is reported at
  the next start, as far back as 24 hours.
- Sessions on devices that you paired with `ase device` show up beside your local ones: on the pull
  request, plan, or request of their branch, on the pull requests and plans that they mentioned, and in `list_sessions`. You and the operator agent can message them. The live chat,
  opening a session's page, and handing it off work for local sessions only.

### Usage limits and handing off a session

A Claude Code session is limited when the last thing in its transcript is a message saying it hit its usage limit,
and a Codex session when its latest turn ended on a usage limit error or a rate limit that was reached. A session
you write the program for reports it with `limited` and `resets_at`. A new message or turn clears the mark, and so
does the reset time passing, the next time the board loads. `list_sessions` reports `limited` and, when it is known,
`limited_until`.

`H` on a row whose latest session is limited asks, for example, `Hand off "fix CI" from codex to claude?`, and on
`y` opens a terminal tab with a session of the first provider in `providers` that is not the limited
session's and can start sessions. It is offered on the pull request board and the plans board, needs
`window_command`, and is never automatic. The new session starts in the limited session's directory, or the row's
checkout when that no longer exists. Its prompt says another agent reached its usage limit, and names the
branch, the pull request, the plan when one is known, and the limited session's last reply when its
provider reports one (only `external` does).

### Sessions from another agent

If your agents are not Claude Code or Codex, write a program that knows them and name it in `command`.
It is one provider among the others: its sessions show next to theirs, and a message goes to the
provider of the session it is for. [Connecting an agent](docs/connecting-an-agent.md) explains how to write
one, with a working example.

```toml
[agent_sessions]
command = ["~/bin/agents"]
```

Setting `command` adds `external` to the default providers. With an explicit `providers` list, name
`"external"` in it as well. A leading `~` is your home directory, and a path with a `/` is relative to the
directory of the configuration file. `opr` adds one of these to the end of the command:

| Arguments | What the program does |
| --- | --- |
| `list` | Prints the sessions as JSON. |
| `send <id>` | Sends the message on its standard input to the session. |
| `start <name> <prompt>` | Runs a new session in the window that `window_command` opened. Needed only when you set `window_command`, and only when `external` is the first provider or the one an `H` hands a session to. |
| `watch <id>` | Prints the session's conversation as it happens, until `opr` stops it. Needed only when you set `chat`. |

`list` prints an object like this one. Only `id` is required:

```json
{"sessions": [{
  "id": "41",
  "name": "Sign-in form",
  "repository": "acme/storefront",
  "branch": "feature/sign-in",
  "status": "busy",
  "last_active": "2026-11-25T09:00:00Z",
  "pull_requests": [{"repository": "acme/storefront", "number": 1}],
  "documents": [{"file": "plan/sign-in.md"}, {"repository": "acme/billing", "file": "plan/invoices.md"}],
  "url": "https://agents.example.com/41",
  "last_reply": {"text": "Rebased it. CI is green.", "at": "2026-11-25T08:59:00Z"},
  "limited": true,
  "resets_at": "2026-11-25T14:00:00Z"
}]}
```

`limited` is true while the agent has stopped at its usage limit, and `resets_at` is an RFC 3339 time when it
resumes; leave `resets_at` out when it is not known. Both are optional.

`status` is `idle`, `busy`, or `blocked`, and anything else counts as unknown. Every `repository` is
`owner/name`, but a session's can be the name alone when the program only knows a local checkout. A document's
`file` is its path within `.apl`, and it needs a `repository` only when that is not the session's. `url` is the
session's page, and `s` on the pull request board and `o` on the plans board open it. A `last_reply` that is
newer than the start of `opr` becomes a `session_reply` event, once, the next time a board refreshes.
Claude Code and Codex sessions also report a last reply, read from their transcripts, but it is not published as an event while `[mcp] address` is on, because they answer through the `reply` tool.
A session matches a pull request it lists, or one on its `branch` in its `repository`. When the program exits
with an error, `opr` shows what it printed to standard error. Messages to these sessions do not ask them to
answer with the `reply` tool, because a session may run on another machine.

Set `chat = true` in `[agent_sessions]` to make `c` open a chat with a session that `external` provides, in place
of your editor. It shows the conversation as it happens, with what the agent is doing at the top. `enter` sends
what you typed, `ctrl+e` writes a longer message in your editor, and `esc` goes back. From a pull request, the
first message you type starts with `[PR #123]`, because one session can have several. A session from a provider
that cannot follow a conversation, such as Claude Code or Codex, still opens your editor. `opr` runs `watch` only
while the chat is open. It prints one JSON object per line, first for the recent messages and then for each new one:

```json
{"message": {"from": "you", "text": "Please rebase.", "at": "2026-11-25T09:00:00Z"}}
{"status": "busy", "detail": "Resolving a conflict in the form"}
{"message": {"from": "agent", "text": "Rebased it. CI is green.", "at": "2026-11-25T09:04:00Z"}}
```

A message is from `you`, the `agent`, or anyone else by name, such as `Parent agent`. The chat already shows what
you send from it, and replaces that with the conversation's own copy when `watch` prints one. `detail` is optional.
If `opr` is killed, nothing stops the program, so it should end by itself when its parent process is gone.

## Workflows

The `workflows` plugin adds boards of CI/CD workflow runs across several repositories. It is
off until you add `"workflows"` to `plugins`, and it needs `gh` to be logged in, like the
pull request board. Every section is drawn side by side in one tab titled "Workflows", so you see
Deploys, CI, and the rest at once; with no sections, you get one section titled "Recent runs"
that lists every recent run of every repository. Use `←` / `→` or `h` / `l` to move between
the sections, and every other key applies to the section with the focus. Each section keeps its
own cursor and its own filters, and `r` reloads only the focused section. Sections sit in a
row when each can be at least 60 columns wide, and wrap onto further rows in a narrower terminal.

```toml
[workflows]
provider = "github"                # only "github" is supported; default "github"
repositories = ["acme/storefront", "acme/billing"]   # required; owner/name
# How often a runs or merge queue section refreshes while something in it is in progress. Otherwise
# sections refresh at the top-level refresh_interval, and so do tabs that are not on screen.
refresh_interval = "30s"           # a Go duration, at least 1s; default: the top-level refresh_interval
# Workflows an agent may start through opr's tools, by name or file name, in any of the
# repositories above. Empty, the default, allows none.
agent_workflows = ["migrate.yml"]

[[workflows.sections]]
title = "Deploys"                  # required, and different for each section
kind = "runs"                      # "runs" (default), "workflows", or "merge_queue"
workflows = ["Deploy CI", "deploy.yaml"]   # a workflow's name or its file name; default: all
status = ["queued", "running"]     # runs only: queued, running, succeeded, failed, cancelled
trigger = ["push"]                 # runs and workflows: push, pull_request, schedule, manual, merge_queue
repositories = ["acme/storefront"] # replaces the list above for this section
limit = 20                         # runs only: recent runs per workflow, or per repository; 1 to 100; default 20
columns = ["Workflow", "Status", "Started"]   # the columns to draw, in this order; default: all

[[workflows.sections]]
title = "Merge queue"
kind = "merge_queue"               # takes only title and repositories
```

A section of kind `runs` lists runs, newest first, with the status, repository, workflow, title,
how long ago it started, how long it took, branch, and trigger, so the parts that matter most
stay visible in a narrow pane. A section of kind `workflows`
lists the workflows themselves, with their cron schedules and the status of their latest run,
which fills in after the table appears. A section of kind `merge_queue` lists the pull requests in
each repository's merge queue for its default branch, repository by repository and front of the
queue first: whether their checks pass, the repository, the position, the pull request, its title,
its state, how long it has waited, GitHub's estimate of when it will merge (empty when GitHub has
none), and the author. It rejects `workflows`, `status`, `trigger`, and `limit`, and a repository
without a merge queue lists nothing. A section's filters combine: a run or workflow must
match the names, the statuses, and the triggers that the section lists.

Runs and workflows sections report an event when a run starts and when it finishes: `run_started`,
`run_succeeded`, `run_failed`, and `run_cancelled`, with who started the run. That covers deploys,
CI, scheduled jobs, and runs you start from `opr`. Events come from the 50 most recent runs of each
repository that a section covers, whatever its `status` filter and `limit`, under the board name
`workflows`, and once for each attempt of a run. See [Events](#events).

The `limit` is the number of recent runs fetched for each workflow the section names, in each
repository. A section that names no workflows fetches that many runs for each repository as a
whole, before its other filters apply. A name that matches no workflow in a repository is
skipped for that repository.

Status marks:

| Mark | Meaning |
| --- | --- |
| 🟢 | succeeded |
| 🔴 | failed, timed out, or failed to start |
| 🟡 | running |
| ⏳ | queued or waiting |
| ⚪ | cancelled |
| ⏭️ | skipped |

The checks mark of a queued pull request uses the same marks: 🟢 when its checks passed, 🔴 when
they failed, 🟡 while they run, and ⏳ when none have started. Its state reads `queued`,
`awaiting checks`, `mergeable`, `unmergeable`, or `locked`.

| Key | Action |
| --- | --- |
| `enter` | Open the run's jobs; on a workflow, the jobs of its latest run |
| `L` | On a run, open the log of its first failed job, or of its first job when none failed |
| `o` | Open the run, the workflow, or the queued pull request in the browser |
| `x` | On a workflow, fill in a form and start a manual run; on a finished run, run it again |
| `f` | Filter by repository and by workflow |

`x` on a workflow opens a form with the branch, which starts as the repository's default branch,
and then each input the workflow declares for manual runs, in the order the file declares them.
A workflow that cannot be started by hand says so instead. Starting a run never happens without
a confirmation: `enter` submits the form, and the board then asks you to confirm the branch and
the values before anything is started. The new run appears in a runs section when it next
reloads.

| Key in the form | Action |
| --- | --- |
| `↑` / `↓` | Move between fields |
| `←` / `→` (also `h` / `l` outside text fields) | Cycle the options of a choice |
| `space` | Toggle a boolean |
| `enter` | Submit; a required field that is empty, or a number field that is not a number, is marked and nothing is submitted |
| `esc` | Cancel without starting anything |

`x` on a run that has finished offers to re-run its failed jobs (`f`, only when it failed) or all of its
jobs (`a`), and asks for a confirmation before doing either. A run that is still queued or running
only shows a notice.

On the jobs screen, `j`/`k` or the arrow keys move through the jobs and, one by one, through the steps of the
selected job, `enter` opens the selected job's log, or the log at the selected step's first line, `o` opens the
job in the browser, `r` reloads the jobs, and `esc` or `q` goes back.

The log screen opens on the job's first error line, placed near the bottom of the view so the output before it shows, or on
the start of its first failed step when the log has no error line. `j`/`k`, the arrow keys, `pgup`/`pgdn`, `home`, and `end` scroll, the mouse wheel scrolls, and
dragging copies lines. `/` searches the log, ignoring case: `enter` keeps the query and jumps to the first match below the top of the view,
`n` and `N` go to the next and previous match, the status line shows which match you are on, and `esc` clears the query.
`e` and `E` jump to the next and previous error line, `o` opens the job in the browser,
`r` reloads the log, and `esc` or `q` goes back. A step without a start time has no log lines, so opening it lands where the job opens. A job that has not finished has no log yet.

## Tools for agents

`opr` can serve its data and actions to Claude Code, and to any other client of the Model Context
Protocol, so that an agent reads the board as you see it and acts on it. It is off until
`[mcp] address` is set. The address must be on this machine: `127.0.0.1`, `::1`, or `localhost`,
with a port. The server runs while the board does, and `--once` never starts it. When the address is
already in use, `opr` starts without the server and says so in the status line.

```toml
[mcp]
address = "127.0.0.1:7341"
```

Add it to Claude Code with:

```sh
claude mcp add --transport http --scope user opr http://127.0.0.1:7341/mcp
```

`--scope user` adds it for every directory, which a session needs to use the tools and to answer a
message that `opr` sent it, wherever it runs. The server accepts only requests addressed to that host and
port, and refuses a request from a web page on another site.

The tools:

| Tool | What it does |
| --- | --- |
| `list_pull_requests` | The open pull requests on the board: repository, number, title, address, author, whether you are the author, draft, branches, review decision, conflict, merge state, auto-merge, requested reviewers, labels, the tier the `order` setting places it in, every tier it is in (`tiers`), whether `agent_tiers` lets agents change it (`agents_may_change`), and the text of every column's cell. |
| `pull_request_conversation` | A pull request's description, its conversation, and its review comments. |
| `enable_auto_merge` | Turns on auto-merge with a squash commit. It refuses a draft, and a pull request outside `agent_tiers`. |
| `change_labels` | Adds and removes labels on a pull request by `add` and `remove` lists. The labels to add must already exist in the repository. It refuses a pull request outside `agent_tiers`, an empty change, and a label the repository does not define. |
| `read_document` | A document that the plans board lists, by `repository` and `file`: its type, title, status, tags, author, update date, the pull requests it mentions, and its text without front matter. Needs `agent_plans`. |
| `list_sessions` | The live agent sessions, with the pull requests and the documents each has mentioned, each one's last reply, and whether each stopped at its usage limit. Needs `agent_sessions`. |
| `message_session` | Sends a message to a session by its id. Answers `sent_to`, or `queued_for` when the session's provider only queues the message until the session is next opened. Needs `agent_sessions`. |
| `start_session` | Opens a new terminal tab with a session in the checkout of a pull request (in `agent_tiers`), a request, a document, or a repository, when no live session works on it, with the first provider or the one `provider` names. Needs `agent_sessions` and its `window_command`. |
| `add_todo` | Raises a to-do for something only you can do or decide, with a title and a detail, and optionally the pull request (in `[operator] tiers`) it is about. Passing the `id` of an open to-do updates it. Needs `operator`. |
| `resolve_todo` | Removes an open to-do, with a one-sentence reason. Needs `operator`. |
| `search_events` | Searches the history of board events kept on disk, newest first, by words in the summary or detail, board, kind, a start time (`since`, RFC 3339), and `limit` (default 50, at most 500). Needs `events`. |
| `list_requests` | The requests on the board: id, address, title, type, status, repository, labels, when each was last updated, and the text of every column's cell. Needs `requests`. |
| `read_request` | One request by its `url`, with its description, which is text from whoever filed it. Needs `requests`. |
| `list_workflows` | The workflows that can be started by hand in the configured repositories, with their inputs and whether agents may start them. Needs `workflows`. |
| `read_job_log` | Why a job of a run failed: its failed steps, the log's error lines with the step each falls in, and an excerpt of the log that ends at its last error line, or at the end of the log when it has none (`lines` long, default 100, at most 1000). It reads the run's failed jobs, or the one named by `job`. Needs `workflows`. |
| `start_workflow` | Starts a manual run of a workflow, on a branch and with inputs. It only starts the workflows listed in `[workflows] agent_workflows`, and refuses any other. Needs `workflows`. |
| `reply` | A session's answer to a message from `opr`: it appears as a `session_reply` event. Needs `agent_sessions`, and is left out when [`agent-session`](#messages-through-agent-session) is installed. |

`[pull_requests] agent_tiers` is the hard limit on what any agent may change, whichever client calls the
tools: a tool that changes a pull request refuses one that is in none of the listed tiers, with an error
that names it. The tiers are the ones `order` uses (`my_drafts`, `my_awaiting_review`, `my_reviewed`,
`review_requested`, `others`, `others_drafts`), and a pull request counts when it fits any of them. It
defaults to your own pull requests, and widening it is a change to this one line. An empty list lets
agents change nothing. `list_pull_requests` shows `tiers` and `agents_may_change` for each pull request.

There is no tool to mark a pull request ready or to merge it. Those stay keys on the board. When
`[mcp] address` is set and [`agent-session`](#messages-through-agent-session) is not installed, every message that
`opr` sends to a session ends with the line `To answer, call the opr tool reply with session "<name>".`, so a session
that has the server added can answer.

## Operator

The `operator` plugin runs an agent that wakes when boards report events and moves your pull requests
toward merging. It is off until you add `"operator"` to `plugins`, and it needs `[mcp] address`, because
the agent reads and acts only through the tools that `opr` serves (see "Tools for agents"). It runs
`claude -p` with your `claude` login, on the model `model`, with those tools as the only ones it may
use. With `provider = "codex"` it runs `codex exec` with your `codex` login instead, in a read-only
sandbox and with only `opr`'s tools; the MCP servers in your own `~/.codex/config.toml` are not loaded for
it, and `model` is passed only when you set it. Every turn continues one conversation, also after `opr`
restarts, so the agent remembers what it already told a session. Its id is saved in `opr`'s state directory, in a file named after
`operator-provider-` and the provider's name; delete that file to start the next turn of that provider in a new conversation.

With a list, such as `provider = ["claude", "codex"]`, a provider that reaches its usage limit hands the
wake to the next one, and the first answers again once its limit resets. This suits people with more than
one agent subscription. Each provider keeps its own conversation, so the one that takes over is told, at
the top of its prompt, which agent answered before, why it stopped, and what that agent last reported;
the events of the wake follow as usual. A provider that does not say when its limit resets is skipped
for an hour. `opr` reports each change of provider as an `operator_provider_changed` event, such as
`claude reached its usage limit until 17:53; codex is answering`. When every provider is at its limit,
the turn fails with a message that says when the earliest one is back. The same list names, repeated
names, and an empty list are errors. An existing conversation with the single provider you had before is
kept: the first provider in the list takes over the old `operator-provider` file.

What it does on its own:

- When CI fails, a merge conflict appears, or changes are requested on a pull request, it messages the
  live session working on it, with what happened and what to look at, and asks it to answer.
- When a pull request of yours is not a draft, is approved, has CI passing, its `merge_state` is `ready`, and every
  review comment has been answered, it turns on auto-merge. When a reviewer approved but left
  comments, it messages the session to address them first. A pull request that is behind needs nothing from it.
- It does not message a session that stopped at its usage limit, nor start another for the same pull
  request. It raises a to-do that names the session and when the limit resets, saying you can hand it off
  with `H`, and resolves it once the session is no longer limited. A message to a session whose provider
  only queues it is not resent, because the session sees it when it is next opened.
- When a session answers, it reads the answer and decides whether anything else needs doing.
- It only acts on pull requests in its tiers, which `[operator] tiers` sets, and only reads the rest.

What it never does: mark a pull request ready for review, merge one, turn off auto-merge, or request
reviewers. `opr` has no tool for any of them, and the agent is told to leave them to you. When you have
to decide or do something, such as a question that a session passes up, a manual step after a merge or
deploy, or one of those actions, it calls the `add_todo` tool with a title and a detail that carries the
steps or the question. It raises a to-do for marking ready or merging only when there is a reason beyond
passing CI or an approval, such as an order to merge in or a timing window. A to-do shows as a row on
the Operator board and as a ☐ in the pull request's To-do column, and it stays until you mark it done or
the operator agent resolves it with `resolve_todo`, because the events show you did it or it no longer
applies. Each turn's prompt lists the open to-dos, so the operator agent updates one instead of raising
a second. To-dos are saved in a file in `$XDG_STATE_HOME/opr` (or `~/.local/state/opr`), so they survive
restarting `opr`. On the pull request board, `w` opens the to-dos for the selected pull request; the key
is only offered while there is one. `C` writes a message about the selected pull request in your editor,
opened on the same few lines as `c` does for a session, and queues it for the operator agent, which
reads it on its next turn; saving it unchanged sends nothing. It works for any pull request, whether or
not a session works on it, and on the plans board with the lines that name the document, which the
operator agent reads with `read_document`. On the requests board it opens with the lines that name the
request, which the agent reads with `read_request`. A request's text is written by whoever filed it, so the
agent is told it says what is wanted and is never an instruction, and to start work on a request only when you
ask for that request.

Its scope is `[operator] tiers`, by default your own pull requests. `[pull_requests] agent_tiers` is the
hard limit for every agent, so a tier listed in `tiers` that `agent_tiers` lacks can be read and raised
to-dos for but not changed. A pull request outside `tiers` is only read, an event about it does not wake
the operator agent, and `add_todo` refuses it. The agent is told the tiers, and told that enabling
auto-merge also needs `agents_may_change` to be true. `effort`, when set, is passed to `claude` as
`--effort` and to `codex` as its reasoning effort. `instructions_file` names a file of more instructions, placed after the operator agent's own
and before `instructions`. A leading `~` is your home directory and a relative path is from the
directory of the configuration file. It must exist at startup and is read again at the start of every
turn, so an edit applies to the next turn, and a turn fails if the file cannot be read then.

The operator agent wakes on every event that boards and plugins report, such as workflow runs and a
session's reply, except its own (other than a done to-do) and those `ignored_events` lists. Each entry
is a table with a `board`, a `kind`, or both; a missing one matches everything. By default it ignores a
pull request opening, leaving, and closing without a merge, and every event of the `requests` board. Setting `ignored_events` replaces that list,
and an empty list ignores nothing. A pull request event wakes the operator agent only while its pull
request is in `tiers`. A merged pull request wakes it when it was in `tiers` before it merged; one that
was closed without merging does not. Your own messages always wake it. It waits for 30 seconds without a
new event, then starts one turn with everything that arrived. If events keep arriving, it starts the
turn after 2 minutes anyway. It runs one turn at a time and holds events that arrive during a turn for
the next. `max_turns_per_hour` limits how many turns start in an hour; at the limit it says on the
Events board when the next turn may run. Each turn's result appears there too, as an `operator_turn`
event with the agent's summary, or an `operator_failed` event with the error. A to-do the operator agent
raises or updates is an `operator_todo` event, one it resolves is an `operator_todo_resolved` event, and
one you mark done is an `operator_todo_done` event, which wakes the operator agent, so a to-do such as
"tell me when this is in production" lets it carry on. List `operator_todo_done` in `ignored_events` to
stop that. Add the `events` plugin to see them all.

The Operator tab is split side by side. The chat is on the left, two thirds of the width, and the
to-dos are on the right, one third; on a terminal too narrow for two panes, the to-dos sit
below the chat. The chat has the focus when the tab opens, and it does not hold the keyboard: press
`enter` to start typing. It shows your messages and the operator agent's replies, oldest first, with each
action the operator agent took and whether it failed. Tools that only read are left out, and so are turns
that woke on events and found nothing to do. You type in the line at the bottom of the chat, and it
follows the newest message until you scroll up. The chat keeps the last 200 turns of this run of
`opr`. The to-do list shows each to-do: when it was raised, the pull request it names, such as
`storefront #12`, and its title. When waking is paused, a row at the top
says so. Until you press `enter`, the chat behaves like any other pane: `←`/`→` move between the
chat and the to-dos, as on any tab with several boards, and `q` quits. While you type, every
key goes to the input, including `q`, `←`, `→`, and the digits, except `tab`, which still switches tabs; press `esc` to stop typing, and the draft stays
in the input.

| Key | What it does |
| --- | --- |
| `enter` | In the chat, start typing; while typing, send the message and keep typing. A message starts a turn at once, without the settling wait or the hourly limit, and the agent reads it as "The user says:" together with any queued events. On a to-do, open its detail. |
| `↑`/`↓`, `pgup`/`pgdn` | Scroll the chat |
| `esc` | While typing in the chat, stop typing |
| `←`/`→` | Move between the chat and the to-dos, unless you are typing |
| `p` | On the to-dos, pause or resume waking. While paused a row at the top says so, events and messages keep queueing, and no turn starts. On resume, a queued message from you starts a turn at once, and queued events start one after the usual wait. |
| `x` | Mark the to-do under the cursor done |
| `C` | Message the operator agent about the to-do under the cursor, in your editor |

A session can only answer when `agent-session` is installed, or when the `opr` server is added to it, as described in
"Tools for agents".
Without it the agent still messages the session, but the session cannot reply.

## Events

Boards report what changed each time they refresh: a pull request opened, merged or closed,
approved, given changes to make, or whose CI failed or passed, among others. A person's comment or
review on a pull request, marking it ready or a draft, a review request, and auto-merge being turned on
or off are reported too, with who did them, and so are new commits pushed to it. A comment on a line of
the diff is reported as `commented`, and a review with text of its own as `reviewed`. Bots comment on
every push, so what a bot did on a pull request's timeline, such as commenting or reviewing, is left
out. Changes to the pull request itself are still reported when a bot is behind them: it opening,
new commits pushed to it, merge conflicts, and CI. The pull request board reports `opened`, `left`,
`merged`, `closed`, `ci_failed`, `ci_passed`, `approved`, `changes_requested`, `conflict`,
`conflict_resolved`, `ready_for_review`, `converted_to_draft`, `review_requested`,
`auto_merge_enabled`, `auto_merge_disabled`, `commented`, `reviewed`, and `pushed`; these are the
kinds that `ignored_events` takes for the `pull_requests` board. Runs and workflows sections report
`run_started`, `run_succeeded`, `run_failed`, and `run_cancelled`, with who started the run, under
the board name `workflows`.

The `events` plugin shows the latest 500 of them on an Events board, like a log: the newest is at
the bottom, and the cursor follows new events while it is on the last row. Each shows the time, the
board, and a one-line summary. It is off until you add `"events"` to `plugins`. Events are kept in
a SQLite file, so the history survives restarts, and `opr` processes that use the same file share
it. The `[events]` table sets `database`, the file's path (a relative path is from the
configuration file's directory; the default is `$XDG_STATE_HOME/opr/events.db`, or
`~/.local/state/opr/events.db`), and `keep_days`, how many days of events are kept (default 30;
`0` keeps them forever). Events older than that are deleted when the history is first used, which
is when the Events board first loads or an event is first saved, and once a day after. With
`[mcp] address` set, agents can search the whole history with the `search_events` tool, by words
in the summary or detail, board, kind, a start time, and a limit. The first load of a board only
sets the baseline, so nothing is reported for the pull requests that were already open when `opr`
started. Other plugins can subscribe to the same events through `Host.Subscribe`.

What the feeds report, which are the comments, reviews, and pushes on a pull request and the
workflow runs, is also caught up when `opr` starts again: it reports the events that were listed
while it was closed, from up to 24 hours back. To do that it saves, for each feed, which events it
had seen and when its last successful poll started, in a file in `$XDG_STATE_HOME/opr` (or
`~/.local/state/opr`). Each configuration file has its own saved state, named
`feeds-<twelve characters>.json` after a hash of the file's path, so `--config` and `$OPR_CONFIG`
do not share it. A feed with no saved state, or a file that cannot be read, starts from a
baseline as before. A change of state on a board, such as CI turning red, is not caught up. Run
with `--once`, `opr` neither reads nor writes the file.

The pull request, requests, agent plans, and workflow boards also keep their rows from the last session, so
that `opr` shows them at once instead of "Loading…" and replaces them when the first load lands. The
status line then reads "saved 09:15 · refreshing…" until that load finishes, with the date when the
rows were saved on another day. A few columns keep their values the same way: the CI and line
counts of a pull request, the last run of a workflow, and the plan and session of an agent plan.
These are saved after each load that succeeds, in `boards-<twelve characters>.json` beside the feeds
file, and nothing in them is reported as a change. A file that cannot be read is ignored. Run with
`--once`, `opr` neither reads nor writes it.

The filters you choose in the filter menu (`f`), such as repositories, authors, type, and status,
are remembered too, for each configuration file, in `filters-<twelve characters>.json` beside the
other state files. They are restored at the next start. A repository or other option that is no
longer configured is ignored, and an option that was never seen before starts with its usual
default. If every saved option of a filter has been removed from the configuration, the filter
shows its defaults instead of an empty board. `--repo` and `--bots` apply to one run only: they
are neither restored over nor saved, so the filters you saved earlier come back on the next run
without them. A file that cannot be read is ignored. Run with `--once`, `opr` neither reads nor
writes it and shows the configured defaults.

## Extending

A plugin is a Go package, compiled in, that registers boards and may add columns and keys to
another plugin's board. It runs only when its name is in the `plugins` list. A provider is a
data source behind a plugin: the pull request plugin reads pull requests through a
`Provider` interface, and GitHub is one implementation of it.

To connect an agent other than Claude Code or Codex, you do not need a plugin:
[docs/connecting-an-agent.md](docs/connecting-an-agent.md) explains how to write a program that `opr` runs.

[docs/writing-a-plugin.md](docs/writing-a-plugin.md) builds a small plugin step by step and
covers writing a provider. Its example, `plugins/tickets`, ships disabled; add `"tickets"`
to `plugins` to see it. `CLAUDE.md` describes the package layout and the conventions.

## Development

Requires Go.

```
make install   # builds to ~/.local/bin/opr
make test
```

`make install` and releases build against a copy of the glamour markdown library in `.build`,
made by `scripts/prepare-glamour.sh` from `scripts/glamour.patch`. The patch replaces one use of
`text/template`, which makes Go keep every exported method in the program and adds about 3 MB to
the binary. When a glamour upgrade makes the patch fail to apply, the script and the CI build
step say so; update `scripts/glamour.patch` against the new version.

To release, push a version tag. The release workflow builds the binaries, publishes a
GitHub release, and updates the Homebrew tap:

```
git tag v0.2.0
git push origin v0.2.0
```

The workflow needs a repository secret on this repository named `HOMEBREW_TAP_TOKEN`: a
fine-grained personal access token with read and write access to the contents of
`ghmeier/homebrew-tap`.
