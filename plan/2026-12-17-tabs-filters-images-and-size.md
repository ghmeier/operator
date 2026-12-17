---
title: Tabs from screens, remembered filters, images, and binary size
status: draft
tags: [host]
created: 2026-12-17
updated: 2026-12-17
next_step: Wait for the user to approve the plan and pick the linked-commit features
---

# Tabs from screens, remembered filters, images, and binary size

## Goal

- Tabs stay visible and usable while a screen is open. Each tab keeps its own open screens, so a half-filled workflow form is still there after a visit to the operator's to-dos.
- `1` to `9` go to a tab. The tab bar shows each number, and the `tab` key is listed in the help line with the other keys.
- Filters are the same after a restart as before it.
- Images in pull request descriptions, comments, and apl documents are drawn in terminals that support it, and are never dropped without a trace elsewhere.
- `make install` builds a binary the size of a released one.

## Approach

### Tabs and screens (host, `internal/plugin`)

- The screen stack moves from `Model` to `tab`, together with the board each screen belongs to. A screen opens in the tab of the board its effect belongs to, even when another tab is showing by then.
- `View` draws the tab bar above the open screen when there is more than one tab. The screen's height and the mouse position it receives account for that line.
- `tab`, `shift+tab`, and `1` to `9` are handled by the host before the screen. Digits go to the screen while it reports `Typing`. An open question, filter menu, or choice takes every key first, as now.
- The workflow form reports `Typing` while a text or number field has focus, and no longer uses `tab` for the next field; up and down already do that.
- The tab bar shows ` 1 Pull requests `. Tabs past the ninth have no number. `tab` `next tab` moves to the help line, on boards and screens, only when there is more than one tab.

### Remembered filters (host, `internal/plugin`)

- A state file `filters-<configuration>.json` beside the saved boards, written with `stateWriter`. It maps board name and facet title to each value's on or off state, so a value that appears later still gets its default.
- Restored in `InteractiveModel`, so `--once` still prints the configured defaults.
- A facet set by a command-line flag (`--repo`, `--bots`) wins for that run and is not saved. `Facet` gets a field that says so, and the pull request plugin sets it.

### Images (`internal/ui`, `internal/plugin`, the markdown screens)

- Kitty's graphics protocol with Unicode placeholders: the image is sent to the terminal once and drawn by ordinary characters in the text, so scrolling, cutting, and redrawing work as they do for text. Measured: the placeholder is one column wide to `lipgloss` and survives `ansi.Truncate`.
- The image is passed as a path to a cached PNG, so the escape sequence is short. Writes share one locked output with Bubble Tea's renderer, so a sequence cannot land inside a frame.
- Top-level setting `images = "auto"`, or `"off"`. `auto` draws in kitty and Ghostty, outside tmux.
- Everywhere else, and for an image that fails to load, the text shows the alt text and the address. Today an `<img>` tag, which is what GitHub writes for a pasted screenshot, disappears completely.
- The pull request `Provider` gets a method that fetches an image. The GitHub provider fetches only attachments hosted by GitHub, with `gh api`, which was checked against a private repository. An image on any other host stays a link, so opening a description tells nobody it was read.
- apl documents read image files relative to the document.

### Binary size

| Build | Size | Compressed |
| --- | --- | --- |
| `make install` today | 32.4 MB | |
| With `-s -w`, as releases are | 23.1 MB | 8.8 MB |
| Also without SQLite | 20.4 MB | 7.1 MB |
| Also without the MCP SDK | 17.8 MB | 6.3 MB |

`make install` gets `-trimpath -ldflags "-s -w"`. SQLite and the MCP SDK stay: replacing them means writing our own event search and our own MCP server to save 5.3 MB.

## Steps

1. Branch `smaller-local-binary`: the Makefile. Verified by comparing file sizes and `opr --version`.
2. Branch `inline-images`: images. First because it is the least certain. Verified with provider and rendering tests, and by looking at a pull request with screenshots in kitty.
3. Branch `tabs-from-screens`: tab numbers, the help line, and screens kept per tab. Verified with host tests, including a workflow form left and returned to.
4. Branch `remembered-filters`, from `tabs-from-screens`, because both change the host model. Verified with host tests that restart the model, and one for `--repo`.

Steps 1, 2, and 3 can run at the same time in separate worktrees. The README changes with each step.

Linked commits are not part of this plan until the user picks from the options.

## Risks

- Images depend on the terminal. Step 2 starts with one hard-coded image in the real screen before anything else is built.
- An effect that finishes after the user has switched tabs could open a screen or a question in the wrong tab. Step 3 tests this.
