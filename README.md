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

In a terminal, `opr --setup` asks what to show and which repositories you work on, shows the changes, and writes
`~/.config/opr/config.toml` when you agree. Repositories are a list to tick: the ones in the file, and the clones
it finds in the directories that hold them, or in `~/git` and beside the clone you are in when the file has none.
Unticking one removes it from the file. Then it checks your machine and says what to fix. It can also offer to
install and set up [`ase`](https://github.com/ghmeier/agent-session) or [`apl`](https://github.com/ghmeier/agent-plan)
for the plugins that use them. Run it again at any time.

A repository is the directory of a clone, or `owner/name` if you have not cloned it. For a clone, `opr` reads the
`upstream` remote, or else `origin`. You can also edit the file yourself:

```toml
repositories = [
  "~/git/storefront",
  { path = "~/work/billing", remote = "company" },    # another remote
  "acme/reports",                                     # not cloned
]
```

`opr --reference` prints every setting. To use another file, pass `--config <path>` or set `OPR_CONFIG`.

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
| ☐ | The operator agent raised a to-do for you about it |

## Plugins

Switch plugins on with `opr --setup`. Where one needs settings of its own, fill in its table from `opr --reference`.

| Plugin | What it adds | Needs |
| --- | --- | --- |
| `pull_requests` | The pull request board. On by default. | `gh` |
| `requests` | GitHub issues and Shortcut stories. `n` starts an agent session on one. | `gh`, or `short` for Shortcut |
| `agent_plans` | Plans, research, and handoffs, with their pull requests. | [`apl`](https://github.com/ghmeier/agent-plan) |
| `agent_sessions` | Your live agent sessions, and a mark on the work they are on. `c` messages one, `a` answers what one waits for, and `H` hands off one at its usage limit. | [`ase`](https://github.com/ghmeier/agent-session), and a supported harness |
| `workflows` | CI runs, logs, and merge queues. `x` starts or reruns a workflow. | `gh` |
| `events` | A searchable history of what changed on the boards. | |
| `operator` | An agent that follows your pull requests and sessions (see below). | A configured harness and `[mcp]` |

`opr` lists and messages Claude Code, Codex, Pi and Antigravity sessions through [`ase`](https://github.com/ghmeier/agent-session), including
those on your other devices. A session shows once its `ase` hooks run. Use `ase setup` and restart the harness.
The first provider starts new sessions when you configure `window_command`. For example, to start
Pi sessions and also see the other three, set this in your config.

```toml
[agent_sessions]
providers = ["pi", "antigravity", "claude", "codex"]
```

Other harnesses can use the [external session provider](docs/connecting-an-agent.md).

## Tools for agents

`opr` can serve its boards and actions to agents over MCP while it runs. Set an address on this machine:

```toml
[mcp]
address = "127.0.0.1:7341"
```

With `agent_sessions` on, `opr --setup` then offers to add it to the supported harnesses you have. To add it by
hand:

```bash
claude mcp add --transport http --scope user opr http://127.0.0.1:7341/mcp
codex mcp add opr --url http://127.0.0.1:7341/mcp
pi mcp add opr --url http://127.0.0.1:7341/mcp --exposure direct
agy mcp add --type http opr http://127.0.0.1:7341/mcp
```

Agents can change only the pull requests in `[pull_requests] agent_tiers`, by default your own, and start only the
workflows in `[workflows] agent_workflows`, by default none. They cannot merge or mark a pull request ready, but they
can turn on auto-merge.

## The operator agent

Set `provider = "pi"` or `provider = "antigravity"` under `[operator]` to choose the background agent.
These providers run `pi -p` or `agy -p` in a fresh directory for each turn. Configure the `opr` MCP
server above first. Pi needs built-in MCP support. Use the `events` plugin for history across turns.
These text responses carry no token counts, tool traces or usage-limit signals for failover.
Pi gets only the `opr` tools, without `reply`, and none of your extensions, skills or context files. Antigravity uses its configured tools and permissions.

For another CLI, set `provider = "external"` and `command = ["my-agent", "--print"]` under `[operator]`.
The command receives instructions, the server URL and the prompt on stdin. It must print the final answer
on stdout and exit zero on success. Configure its tools and model in the harness or command arguments.
This command is independent of the session board's `list` and `send` adapter.

The `operator` plugin wakes an agent when something happens on your boards. When CI fails, a conflict appears, or changes
are requested, it messages the session working on that pull request. It turns on auto-merge for your approved pull
requests once CI passes and comments are answered, and raises a to-do when it needs you. Any connected session can write to
it and get an answer, whether or not it is linked to a pull request, plan, or request. A session that stops to wait for
you becomes a to-do.
It also keeps to-dos for itself, such as a hold you gave it, and for sessions it waits on; the Assignee column names
whose each one is, and the ☐ mark is only for yours.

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
