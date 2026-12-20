#!/usr/bin/env python3
"""A made-up agent for opr, with one session. docs/connecting-an-agent.md explains it.

Replace the parts marked "Your agent" with calls to the real one.
"""
import argparse
import json
import os
import sys
from datetime import datetime, timezone
from pathlib import Path

CACHE = Path(os.environ.get("XDG_CACHE_HOME") or Path.home() / ".cache") / "example-agents"
REPOSITORY = "acme/storefront"
SESSION = "41"


def now():
    return datetime.now(timezone.utc).isoformat()


def messages():
    """Your agent: the session's conversation."""
    try:
        return [json.loads(line) for line in (CACHE / "messages").read_text().splitlines()]
    except FileNotFoundError:
        return [{"from": "agent", "text": "The form is ready for review.", "at": "2026-01-05T09:00:00Z"}]


def send(session, text):
    """Your agent: deliver the message. This one keeps it and answers at once."""
    if session != SESSION:
        raise ValueError(f"there is no session {session}")
    if not text:
        raise ValueError("there is no message to send")
    if os.environ.get("AGENTS_DRY_RUN"):
        print(f"would send to {session}: {text}", file=sys.stderr)
        return
    said = messages() + [{"from": "you", "text": text, "at": now()}, {"from": "agent", "text": "On it.", "at": now()}]
    (CACHE / "messages").write_text("".join(json.dumps(message) + "\n" for message in said))


def list_sessions():
    """Your agent: its sessions, and what each one works on."""
    reply = [message for message in messages() if message["from"] == "agent"][-1]
    session = {
        "id": SESSION,
        "name": "Sign-in form",
        "repository": REPOSITORY,
        "branch": "feature/sign-in",
        "status": "idle",
        "last_active": reply["at"],
        "pull_requests": [{"repository": REPOSITORY, "number": 1}],
        "url": "https://agents.example.com/41",
        "last_reply": {"text": reply["text"], "at": reply["at"]},
    }
    resets_at = os.environ.get("EXAMPLE_AGENTS_LIMIT_RESETS_AT")
    if resets_at:
        # A real agent sets these when the session stopped at its usage limit.
        session.update({"limited": True, "resets_at": resets_at})
    return {"sessions": [session]}


def start(name, prompt):
    """Your agent: run a new session in this terminal window, until it ends."""
    if os.environ.get("AGENTS_DRY_RUN"):
        print(f"would start {name}: {prompt}", file=sys.stderr)
        return
    print(f"Starting {name}. This made-up agent only prints what it was asked.\n\n{prompt}")


def watch(session):
    """Your agent: print the conversation, then each new message as it happens, until stopped."""
    if session != SESSION:
        raise ValueError(f"there is no session {session}")
    for message in messages():
        print(json.dumps({"message": message}), flush=True)
    print(json.dumps({"status": "idle"}), flush=True)


def arguments():
    parser = argparse.ArgumentParser()
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("list")
    commands.add_parser("send").add_argument("session")
    commands.add_parser("watch").add_argument("session")
    begin = commands.add_parser("start")
    begin.add_argument("name")
    begin.add_argument("prompt")
    return parser.parse_args()


def run(options):
    match options.command:
        case "list":
            return list_sessions()
        case "send":
            return send(options.session, sys.stdin.read().strip())
        case "watch":
            return watch(options.session)
        case "start":
            return start(options.name, options.prompt)


if __name__ == "__main__":
    CACHE.mkdir(parents=True, exist_ok=True)
    try:
        printed = run(arguments())
    except ValueError as error:
        sys.exit(str(error))
    if printed is not None:
        print(json.dumps(printed))
