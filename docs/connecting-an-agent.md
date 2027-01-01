# Connecting an agent

`opr` shows Claude Code, Codex, Pi and Antigravity sessions by default, through [`ase`](https://github.com/ghmeier/agent-session). To use any other agent, write a small program that knows
about it and name that program in `[agent_sessions] command`. `opr` itself does not change, and the sessions of
your agent show next to those of the other providers.

The program is the only part that knows the agent: how to sign in, where its sessions are, and how to deliver
a message. `opr` runs it, reads the JSON it prints, and draws the boards.

This guide explains how to put a program together. The exact arguments and JSON are under
[Sessions reference](#sessions-reference) and [Documents reference](#documents-reference).

## Try the example

[`example-agents.py`](example-agents.py) is a complete program with one made-up session. It needs Python 3.10 or
later and nothing else.

Save this as `example.toml`, with the path changed to yours and the repository changed to one of yours.

```toml
plugins = ["pull_requests", "agent_sessions"]
repositories = ["your-organization/your-repository"]

[agent_sessions]
command = ["/path/to/operator/docs/example-agents.py"]
```

The made-up session works on pull request 1 of `acme/storefront`. Change `REPOSITORY` at the top of the example to
your repository, with `owner/name`, and `branch` in `list_sessions` to the head branch of one of its open pull
requests. Then run `opr --config example.toml`: that pull request has a 🤖, `c` writes a message to the session,
and `s` opens its page.

## Build it in steps

Each step is useful without the next:

1. `list`, which puts the session mark on pull requests.
2. `send`, which makes `c` work.
3. `start`, for sessions that `start_session` opens in a window of your choosing.
4. `watch`, which lets `c` open a live chat when you set `chat = true`.

## Follow the conversation

With `chat = true`, `c` opens a chat that runs `watch <id>` and draws each line it prints. Print the recent
messages first, then each new one as it happens, flushing after every line, and keep running until `opr` stops you.
Each line is one JSON object, either `{"message": {"from": ..., "text": ..., "at": ...}}` or
`{"status": ..., "detail": ...}`; the [reference](#sessions-reference) lists what `from` may be.

[`example-agents.py`](example-agents.py) prints the conversation and exits when it has run out of messages, which is
enough to see the chat fill in. A real agent keeps going. When `opr` is killed, nothing stops your program, so end it
when your parent process is gone.

## Linking things together

`opr` matches what the program prints against its boards. A wrong name gives no error; the mark is just missing.

| To link | Print |
| --- | --- |
| A session to a pull request | The pull request in the session's `pull_requests`, or its head branch in `branch` along with `repository`, or, for a session that `start` opened for it, the name it was given along with `repository` |
| A session to a document | The same `file` in the session's `documents`, with a `repository` when it differs from the session's: the checkout's directory name under `[agent_plans] repositories`, and otherwise the repository's name, or `owner/name` when two of yours share the name |

If your agent only knows pull request numbers, look the branch up, for example with `gh`.

## Report a usage limit

When your agent stops because it reached a usage limit, print `"limited": true` on that session, with
`"resets_at"` set to an RFC 3339 time when you know when it resumes. `opr` shows ⛔ on the pull request or
document, and `H` offers to start the same work in a session of another provider, with the branch, the pull
request, and the session's `last_reply` in its prompt. Stop printing `limited` once the session works again.
`opr` stops showing the mark by itself when `resets_at` has passed. To see it with the example, set
`EXAMPLE_AGENTS_LIMIT_RESETS_AT` to a time in the future, such as `2099-01-01T00:00:00Z`.

## Decide what counts as a session

If your agents start other agents, choose whether to list those too. Listing only the one you talk to, with the
pull requests and documents of everything it started, keeps one mark for each piece of work.

## Keep it quick

`opr` runs `list` again each time a board that needs it refreshes, and stops any command after two minutes. If
your agent's server is slow:

- Fetch in parallel.
- Keep what cannot change, such as a merged pull request, in a cache on disk.
- Lock the cache while you write it, because `opr` can run several commands at once.

## When something fails

- Print one plain sentence to standard error and exit with an error. `opr` shows it.
- If only one session cannot be read, leave it out and print the rest. An error hides them all, though the
  sessions of the other providers still show.
- Every session needs an `id`, and a `url` must start with `https://` or `http://`. One bad entry fails the whole
  list.
- Do not retry a `send`. The first try may have worked, and the agent would get the message twice.

## Testing it

Run the commands by hand before `opr` does:

```bash
docs/example-agents.py list
echo "Please rebase." | AGENTS_DRY_RUN=1 docs/example-agents.py send 41
docs/example-agents.py watch 41
```

Give your program a way to show what it would send without sending it, as `AGENTS_DRY_RUN` does here, so that a
test never reaches a real agent. `opr --once` then prints the boards and exits.

Keep credentials out of `opr`'s configuration. The program should use a login that already exists, such as the one
of the agent's own command-line tool.

## Sessions reference

Setting `command` in `[agent_sessions]` adds `external` to the default providers. With an explicit `providers` list,
name `"external"` in it as well. A leading `~` is your home directory, and a path with a `/` is relative to the
directory of the configuration file.

`opr` adds one of these to the end of the command:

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
A session matches a pull request it lists, or one in its `repository` that is on its `branch` or that its `name`
was made for by `start`, such as `storefront-1`. When the program exits with an error, `opr` shows what it printed to standard error. Messages to these sessions do not ask them to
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

## Documents reference

If your documents are not kept by `apl`, name a program that lists them:

```toml
[agent_plans]
repositories = ["~/git/storefront"]
documents = "external"
command = ["~/bin/agents", "docs"]
```

`opr` runs the program in each checkout, which then needs no `.apl` directory, with the arguments it gives `apl`. The
checkouts are `[agent_plans] repositories`, or without it every directory in the top-level `repositories`:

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
