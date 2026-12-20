# Connecting an agent

`opr` shows Claude Code and Codex sessions by default. To use any other agent, write a small program that knows
about it and name that program in `[agent_sessions] command`. `opr` itself does not change, and the sessions of
your agent show next to those of the other providers.

The program is the only part that knows the agent: how to sign in, where its sessions are, and how to deliver
a message. `opr` runs it, reads the JSON it prints, and draws the boards.

The README lists the exact arguments and JSON for [sessions](../README.md#sessions-from-another-agent). This guide
explains how to put a program together.

## Try the example

[`example-agents.py`](example-agents.py) is a complete program with one made-up session. It needs Python 3.10 or
later and nothing else.

Save this as `example.toml`, with the path changed to yours and the repository changed to one of yours.

```toml
plugins = ["pull_requests", "agent_sessions"]

[pull_requests]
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
`{"status": ..., "detail": ...}`; the README lists what `from` may be.

[`example-agents.py`](example-agents.py) prints the conversation and exits when it has run out of messages, which is
enough to see the chat fill in. A real agent keeps going. When `opr` is killed, nothing stops your program, so end it
when your parent process is gone.

## Linking things together

`opr` matches what the program prints against its boards. A wrong name gives no error; the mark is just missing.

| To link | Print |
| --- | --- |
| A session to a pull request | The pull request in the session's `pull_requests`, or its head branch in `branch` along with `repository` |
| A session to a document | The same `file` in the session's `documents`, with a `repository` whose name is the checkout's directory name when it differs from the session's |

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
