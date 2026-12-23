---
title: "agent-sessions: sessions that find and message each other"
status: draft
tags: [agent-sessions]
created: 2026-12-23
updated: 2026-12-23
next_step: Approve the plan, then run the two checks in step 1.
---
# agent-sessions: sessions that find and message each other

`agent-sessions` is a working name for a separate tool, a sibling of `agent-plan`. Replaces
`plan/2026-12-22-cloud-sessions.md`. The tool gets its own repository; this plan moves there once that exists.

## Goal

Agent sessions communicate wherever they run and whichever agent they are, and nobody has to think about where a
session lives or what it is called. You, the operator, or another session send a message to a piece of work, such as
`issue-12`, and the session on it receives the message and can answer.

`agent-plan` holds what lasts. `agent-sessions` carries what is happening now. `opr` shows both and acts on them.

## Not in scope

- A hosted service of our own that stores or passes on messages.
- Git as the transport.
- Moving a running conversation between devices. Claude Code's `--teleport` does that from cloud to laptop.

## Approach

### Sessions

A plugin's hooks register each session, so nobody runs a command. A session has an id, agent, device, repository,
branch, and status (`busy`, `idle`, `blocked`), and the keys of the work it is on, taken from its branch and its
linked plans with the same whole-word rule `opr` uses for requests. A message to work with no session waits. When
several sessions match, the most recently active one gets it, and the sender is told which.

### Getting a message into an agent

| Moment | Claude Code | Codex |
| --- | --- | --- |
| Session starts | `SessionStart` context | `SessionStart` context |
| Between tool calls | `PostToolUse` context | `PostToolUse` context |
| About to stop | `Stop` continues with the message | `Stop` continues with the message |
| Idle | an `asyncRewake` hook that waits for a message and exits with code 2 | no hook found; look at `app-server` |

The Claude Code column is documented. The Codex column was read in its source and has not been run. Known limits:

- `asyncRewake` hooks have a timeout, 600 seconds unless set, so the waiting hook needs a long one or has to renew.
- `Stop` can continue a turn 8 times in a row before Claude Code overrides it.
- Channels also push into a session, but are a research preview with an allowlist, so they are not the basis.

### Program

One Go binary, so that it can embed a network library such as `tsnet`, with a small background process per device that
starts on first use. Commands for people and agents: `who`, `send <work>`, `reply`, `watch`. For `opr`, it answers the
existing `external` provider contract (`list`, `send`, `start`, `watch`), so `opr` needs no change to begin with.

### Devices and trust

A message can make an agent run commands, so sending one is close to running a command on that device.

- Each device has its own key. You approve a device once, and can remove one without touching the others. There is no
  single key shared by all of them.
- Cloud sessions use short-lived keys with fewer rights: they check in, receive, and reply, and cannot start sessions
  or message a person's own device except to answer.
- The receiver checks the sender's rights. The sender's claims are not trusted.
- A message reaches the agent marked with who sent it: a person, the operator, or another session. Only a person's
  own message counts as that person's instruction.
- Encryption and device identity come from an existing library, not from code of our own.

### Networking

Undecided until step 2. Devices behind home routers cannot simply connect to each other, so a library has to solve it.

| | For | Against |
| --- | --- | --- |
| Tailscale (`tsnet`) | Go library; joins by key; short-lived devices | needs an account; the company runs the service that introduces devices |
| iroh | connects by public key, no account; relays can be self-hosted | written in Rust, so Go needs a binding or a second process |
| go-libp2p | Go; identity from keys | not researched; more to assemble |

All three can need a relay when a direct connection fails. That relay is somebody's server, although it only passes on
encrypted traffic.

### Delivery

A message is kept on the sending device until the receiver confirms it, for up to 7 days. Each has an id, so a
repeated delivery is ignored. Both ends have to be awake at some point, and a cloud session that is reclaimed loses
what it had not sent.

## Steps

1. **Prove the two uncertain parts**, with throwaway scripts:
   - Wake: an idle Claude Code session receives a message through a waiting hook, after ten minutes and after an hour.
     Then the same for Codex, or a finding that it cannot.
   - Reach: a cloud session joins a private network and exchanges one message with a laptop, then does so again after
     it has paused. Its web traffic is decrypted and re-encrypted by a proxy that allows only approved sites, so this
     may fail. Use a separate test environment and a short-lived key.
2. **Decide the networking** from the result, and create the repository.
3. **One device.** Hooks, `who`, `send`, `reply`, and the `external` contract, for Claude Code and Codex. Verify: `opr`
   lists the sessions, and a message from its board gets an answer.
4. **Your own devices.** Pairing, removal, delivery after sleep. Verify: a message sent while the other laptop sleeps
   arrives once when it wakes.
5. **Cloud sessions**, if step 1 allows. Cloud sessions do not load plugins from user settings, so find how the hooks
   get there: the repository's own settings or the environment's setup script.
6. **Replace the code in `opr`.** Compare against the list below, make `agent-sessions` the default, then remove the
   `claude` and `codex` providers.

### What `opr` does today that has to survive

Listing without setup, links to pull requests, plans, and requests, usage limits and handing off to another provider,
the last reply as an event, starting a session in a window, and the operator's own tools.

## Risks

- **Cloud sessions may not be able to join.** Steps 3 and 4 are still useful without them.
- **Codex may not wake when idle.** Its messages would wait for the next turn, which is what happens today.
- **Two operators.** Two devices running `opr` could both act on one event. Until step 4 settles who acts, run the
  operator on one device.
- **Hooks change.** Keep each agent's hooks in one adapter, and test against its real program.

## Open questions

- The final name. `agent-sessions` is taken on npm, and `@ghmeier/agent-sessions` is free.
- Is needing a Tailscale account acceptable, if it is what works?
