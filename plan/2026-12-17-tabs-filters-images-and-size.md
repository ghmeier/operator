---
title: Tabs from screens, remembered filters, images, and binary size
status: completed
tags: [host]
created: 2026-12-17
updated: 2026-12-17
next_step: None; everything is on local main
---

# Tabs from screens, remembered filters, images, and binary size

## Goal

- Tabs stay visible and usable while a screen is open. Each tab keeps its own open screens, so a half-filled workflow form is still there after a visit to the operator's to-dos.
- `1` to `9` go to a tab. The tab bar shows each number, and the `tab` key is listed in the help line with the other keys.
- Filters are the same after a restart as before it.
- Images in pull request descriptions, comments, and apl documents are drawn in terminals that support it, and are never dropped without a trace elsewhere.
- The released binary is smaller, and `make install` builds one of the same size.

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

### Release binary size

| Release build | Size | Compressed |
| --- | --- | --- |
| Today | 24.1 MB | 8.8 MB |
| Without `text/template` in glamour | 20.9 MB | 7.7 MB |
| Also with chroma's language files stored compressed (estimated) | about 19.2 MB | about the same |
| Also compiled without inlining | 1.6 MB less | 0.9 MB less |

glamour formats a few elements with `text/template`, which looks methods up by name while running. That makes Go's linker keep every exported method in the program. glamour only ever fills `{{.text}}` into a format, so a plain string replacement does the same job. No other package in the program triggers this.

A 35-line patch to that one function is kept in the repository. The release build and `make install` apply it to a temporary copy of the glamour version in use and build against that. A glamour upgrade that changes the function makes the patch fail, in CI as well as at release time. Compiling without inlining is not proposed, because it makes the program slower.

`make install` also gets `-trimpath -ldflags "-s -w"`, so a local build is the size of a release.

## Steps

1. Done, on local `main`. Branch `inline-images`: images. Verified with provider and rendering tests, and by looking at a pull request with screenshots in kitty.
2. Done, on local `main`. Branch `tabs-from-screens`: the tab bar as a frame around whatever a tab shows, tab numbers, the help line, and screens kept per tab. Verified with host tests, including a workflow form left and returned to. Runs at the same time as step 1.
3. Done, on local `main`. Branch `remembered-filters`, from `tabs-from-screens`, because both change the host model. Verified with host tests that restart the model, and one for `--repo`.
4. Done, on local `main`. Branch `smaller-release-binary`. Verified by comparing release build sizes and rendering the same markdown before and after.

Linked commits have their own plan: `plan/2026-12-17-plans-and-their-pull-requests.md`.

## Risks

- Images depend on the terminal. Step 1 starts with one hard-coded image in the real screen before anything else is built.
- An effect that finishes after the user has switched tabs could open a screen or a question in the wrong tab. Step 2 tests this.
