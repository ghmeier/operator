# operator

`opr` is a terminal board for the work you are waiting on. It lists open pull requests across your repositories, and
lets you read diffs, comment, review, and merge. Plugins add boards for issues, plans, agent sessions, and CI runs.

## Install

On macOS or Linux, with [Homebrew](https://brew.sh):

```bash
brew install --cask ghmeier/tap/opr
```

That installs `opr` and [`gh`](https://cli.github.com). If a plugin you turn on uses
[`ase`](https://github.com/ghmeier/agent-session) (agent sessions) or [`apl`](https://github.com/ghmeier/agent-plan)
(plans), `opr --setup` offers to install it. Without Homebrew, download the archive for your machine from the
[releases](https://github.com/ghmeier/operator/releases), put `opr` on your `PATH`, and install `gh`;
setup then says where to download `ase` and `apl`.

## Set up

```bash
gh auth login
opr --setup
```

`opr --setup` writes `~/.config/opr/config.toml` if there is none, then checks it and your machine and says what to fix.
If a plugin you turned on uses `ase` or `apl`, it first offers, in a terminal, to install it and to run `ase setup` or
`apl setup`, which add their plugin to Claude Code and Codex and ask before letting either run it without your
permission. `agent_plans` needs `apl` unless you give it another program for its documents, so
setup reports a missing `apl` as a problem; everything else works without either.

List the directories of your clones in the file and run it again until it reports no problems:

```toml
plugins = ["pull_requests"]
repositories = [
  "~/git/storefront",                                 # a clone; its remote says which repository it is
  { path = "~/work/billing", remote = "company" },    # the remote to use, when it is not upstream or origin
  "acme/reports",                                     # not cloned: its pull requests, issues, and CI only
]

[github]
review_team = "engineering"        # optional
```

The repository of a directory is read from its `upstream` remote, or else its `origin` remote, so a clone of a fork
shows the original. To work on the fork itself, write `{ path = "~/git/storefront", remote = "origin" }`. A directory
that is missing or cannot be read is left out, so one file can serve several machines, and `opr --setup` says why.

Pull requests, workflows, GitHub issues, and plans all use `repositories`, and a plugin's own setting replaces it for
that plugin. Keep it above the first `[table]`.

`opr --reference` prints every setting with its default. To use another file, pass `--config <path>` or set
`OPR_CONFIG`.

## Usage

```bash
opr                    # open the board
opr --repo storefront  # start with one repository selected (repeatable)
opr --bots             # start on bot-authored pull requests
opr --once             # print every board and exit
```

The help line shows the keys for the current screen. The main ones on the pull request board:

| Key | Action |
| --- | --- |
| `enter` | Read the diff; there, `c` comments on a line and `s` switches split and unified |
| `p` | Read the description and conversation; there, `e` edits and `c` comments |
| `a` | Approve, request changes, or comment |
| `m` | Merge, or turn auto-merge on or off |
| `d` | Mark ready for review, or convert to draft |
| `t` / `L` | Request a review / change labels |
| `x` | Close |
| `v` / `o` | Check out in your editor (needs [worktrunk](https://worktrunk.dev)) / open in the browser |
| `f` / `r` | Filter / refresh |
| `tab` | Next tab |
| `q` | Quit |

Comments added to a pending review are lost if you quit before submitting it with `a`.

| Mark | Meaning |
| --- | --- |
| 📝 | Draft |
| 🚢 | Ready to merge |
| ✅ / ❌ | Approved / changes requested |
| ✋ | Waiting for a review from you or your team |
| ♻️ / ⏩ | In the merge queue / auto-merge on |
| 💥 / ⏫ | Conflicts with / behind the base branch |
| 🟢 / 🔴 / 🟡 | CI passing / failing / running |
| 🤖 | An agent session is working on it; ⚡ busy, ❗ waiting for you, ⛔ at its usage limit |
| ☐ | The operator agent raised a to-do about it |

## Plugins

Add a plugin's name to `plugins` and, where it needs settings of its own, fill in its table from `opr --reference`.

| Plugin | What it adds | Needs |
| --- | --- | --- |
| `pull_requests` | The pull request board. On by default. | `gh` |
| `requests` | GitHub issues and Shortcut stories. `n` starts an agent session on one. | `gh`, or `short` for Shortcut |
| `agent_plans` | Plans, research, and handoffs, with their pull requests. | [`apl`](https://github.com/ghmeier/agent-plan) |
| `agent_sessions` | Your live agent sessions, and a mark on the work they are on. `c` messages one, and `H` hands off one at its usage limit. | `claude` or `codex` |
| `workflows` | CI runs, logs, and merge queues. `x` starts or reruns a workflow. | `gh` |
| `events` | A searchable history of what changed on the boards. | |
| `operator` | An agent that follows your pull requests and sessions (see below). | `claude` or `codex`, and `[mcp]` |

With [`ase`](https://github.com/ghmeier/agent-session) on your `PATH`, `opr` uses it to message sessions, including those
on your other devices.

## Tools for agents

`opr` can serve its boards and actions to agents over MCP while it runs. Set an address on this machine:

```toml
[mcp]
address = "127.0.0.1:7341"
```

Then add it to Claude Code:

```bash
claude mcp add --transport http --scope user opr http://127.0.0.1:7341/mcp
```

Agents can change only the pull requests in `[pull_requests] agent_tiers`, by default your own, and start only the
workflows in `[workflows] agent_workflows`, by default none. They cannot merge or mark a pull request ready, but they
can turn on auto-merge.

## The operator agent

The `operator` plugin wakes an agent when something happens on your boards. When CI fails, a conflict appears, or changes
are requested, it messages the session working on that pull request. It turns on auto-merge for your approved pull
requests once CI passes and comments are answered, and raises a to-do when it needs you. Any connected session can write to
it and get an answer, whether or not it is linked to a pull request, plan, or request. A session that stops to wait for
you becomes a to-do.

In its tab, press `enter` to chat with it, `p` on the to-dos to pause it, and `x` to mark a to-do done.
`[operator] tiers` sets which pull requests it acts on.

## More

- [Connecting an agent](docs/connecting-an-agent.md): show sessions or documents from your own tools.
- [Writing a plugin](docs/writing-a-plugin.md)

## Development

Requires Go.

```bash
make install   # builds ~/.local/bin/opr
make test
```

To release, push a `v*` tag. The workflow publishes to GitHub and updates the Homebrew tap with the
`HOMEBREW_TAP_TOKEN` secret.
