---
title: "agent-sessions: sessions that find and message each other"
status: draft
tags: [agent-sessions]
created: 2026-12-23
updated: 2026-12-23
next_step: Approve step 1, the wake test on one device.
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
- Anything that needs a paid service or an account with one, such as Tailscale.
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

One Go binary, like `opr`, so it installs without a runtime. Sessions on a device talk through a Unix socket that only
your user can open, served by a small background process that starts on first use. Messages waiting for a session are
kept on disk. Commands for people and agents: `who`, `send <work>`, `reply`, `watch`. For `opr`, it answers the
existing `external` provider contract (`list`, `send`, `start`, `watch`), so `opr` needs no change to begin with.

Three choices keep other devices possible without building for them now: ids are unique across devices, a message
names its work and its sender but never a socket or path, and delivery is confirmed by id.

### Devices and trust

On one device, the socket's file permissions are the boundary: any program running as your user can already do what a
session can. No keys are needed.

A message reaches the agent marked with who sent it: a person, the operator, or another session. Only a person's own
message counts as that person's instruction.

Across devices, sending a message is close to running a command on the other one. So each device gets its own key, is
approved once, and can be removed alone. The receiver checks the sender's rights, and encryption comes from an
existing library.

### Networking

Later, and only for step 4. Without any service, what is possible depends on where the devices are:

| Situation | Without any service |
| --- | --- |
| Same network | Yes. Devices find each other by local discovery (mDNS) and connect directly. |
| Different networks, one reachable from outside | Yes, for example over SSH or a forwarded port. |
| Different networks, neither reachable | No. Something both can reach has to introduce them. |
| A cloud session | Not directly: it is unreachable from outside, and its own traffic leaves through a restricted proxy. |

Mullvad does not fill the gap. It hides a device's traffic, does not connect a customer's devices to each other, and
ended port forwarding in 2023. While it is on, its local network sharing setting has to allow the first row.

If the third row matters in practice, iroh is the candidate: free public relays, no account, and relays only pass on
encrypted traffic. Until then a message waits until the devices share a network.

### Delivery

A message is kept on the sending device until the receiver confirms it, for up to 7 days. Each has an id, so a
repeated delivery is ignored.

## Steps

1. **Prove the wake**, with throwaway scripts: an idle Claude Code session receives a message through a waiting hook,
   at once, after ten minutes, and after an hour. Then the same for Codex, or a finding that it cannot.
2. **One device.** Create the repository. Hooks, `who`, `send`, `reply`, and the `external` contract, for Claude Code
   and Codex. Verify: two sessions exchange messages by naming work, `opr` lists both, and a message from its board
   gets an answer.
3. **Replace the code in `opr`.** Compare against the list below, make `agent-sessions` the default, then remove the
   `claude` and `codex` providers.
4. **Your other devices, on the same network.** Discovery, pairing, removal, delivery after sleep. Verify: a message
   sent while the other laptop sleeps arrives once when it wakes. Gets its own plan.
5. **Different networks and cloud sessions**, only if step 4 leaves a gap worth closing.

### What `opr` does today that has to survive

Listing without setup, links to pull requests, plans, and requests, usage limits and handing off to another provider,
the last reply as an event, starting a session in a window, and the operator's own tools.

## Risks

- **The waiting hook may not last.** If a long wait is cut off, idle sessions stop receiving. Step 1 settles this.
- **Codex may not wake when idle.** Its messages would wait for the next turn, which is what happens today.
- **Hooks change.** Keep each agent's hooks in one adapter, and test against its real program.
- **Two operators**, once there are several devices. Step 4 has to settle which one acts.

## Open questions

- The final name. `agent-sessions` is taken on npm, and `@ghmeier/agent-sessions` is free.
