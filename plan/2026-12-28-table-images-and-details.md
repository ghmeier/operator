---
title: Images in markdown tables and indented details blocks
status: active
last_pr: 124
next_step: PR 124 needs a look in kitty or Ghostty; markdown-details-blocks is being implemented
tags: [host]
created: 2026-12-29
updated: 2026-12-29
---
# Images in markdown tables and indented details blocks

## Goal

A screenshot in a markdown table is drawn in its cell, and a `<details>` block reads as a titled, indented section. Descriptions, comments, and agent plan documents all get both. Chats and other markdown screens without images get the details blocks.

## Approach

### Images in tables

`ui.MarkdownImages` marks images in table rows and in links as `Inline`, and `internal/images` skips both. Replace `Inline` with `InTableRow` and `InLink`. Only images in links stay undrawn. `withTextImages` still keeps both kinds within their line.

glamour lays the table out, and the gallery replaces cells afterwards:

1. Each loaded image in a table row becomes a run of one private-use character, as long as the image is wide in columns. Each image gets its own character (from U+E000), skipping characters the body already uses. A run is easy to measure when the renderer breaks it.
2. Every row of a table that has a loaded image, except the delimiter row, gets U+034F (zero columns wide) at the start of its first cell. It tells a new row from a wrapped line. It goes directly before an image that starts the cell, with no space, because a space lets the image wrap onto the next line. Before any other content the space stays, because `_italic_` does not open after a non-space.
3. Render. If the longest run of an image is shorter than its width, the column is narrower than the image: shrink the image to the run and render again, until no run is broken. Widths only decrease, so this ends. Nothing is sent to the terminal until the sizes are final.
4. Rebuild each logical row (a marked line and the lines up to the next marked line or the table's end). Cut the lines into cells at the `┼` positions of the table's rule line. In each cell, the line with a run becomes the image's rows, and later lines of the cell move below it. Pad the cells to the same height and join them with the separator. Text in the other cells wraps beside the image.
5. Leave one empty row, with separators, below a row with an image unless it is the last row.

An image that is not loaded keeps its alt text and address in the cell.

### Details blocks

`internal/ui` splits a body at top-level `<details>` blocks and renders each part with a function it is given, so the gallery passes its own renderer and images and tables inside a block are sized for the narrower width.

- `▾ Summary` in bold at the normal text margin, then the content two columns further in and two columns narrower. Nested blocks indent again. Always open; nothing collapses.
- One empty line between a block and what surrounds it.
- Summary: tags removed, character references decoded, whitespace collapsed, control characters removed, wrapped to the width. Without a summary the title is `Details`, as in a browser.
- Tags in code are text. A block that is never closed, and one inside a list item or a quote, renders as today.

## PRs

### PR 1: Images in tables
- **Branch:** `markdown-table-images` (from `origin/main`)
- **Key files:** `internal/ui/markdownimages.go`, `internal/images/gallery.go`
- **Done when:** a table shaped like the one in gazebo #22026 draws all its images at 100, 140, and 180 columns, with every line within the width.

### PR 2: Details blocks
- **Branch:** `markdown-details-blocks` (from `markdown-table-images`)
- **Key files:** `internal/ui/markdown.go`, a new file beside it, `internal/images/gallery.go`
- **Done when:** a details block with a list, code, a table, and an image renders indented through both `ui.RenderMarkdown` and `Gallery.Render`.

## Risks and open decisions

- A real terminal has to confirm that images in cells draw correctly; tests only see the characters.
- Images in narrow terminals and in tables with many columns are small.
