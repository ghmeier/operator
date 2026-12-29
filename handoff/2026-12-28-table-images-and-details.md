---
title: Images in markdown tables and indented details blocks
status: closed
tags: [host]
branch: main
created: 2026-12-29
updated: 2026-12-29
---
# Images in markdown tables and indented details blocks

## Context

Continues `plan/2026-12-28-table-images-and-details.md`, which is completed. It started from gazebo #22026, whose screenshots all sit in a table.

## Done

- Images in table cells are drawn in their cells (PR 124): `internal/images/tableimages.go`, with table cells found by `ui.MarkdownTables`.
- `<details>` blocks show a bold title with indented content (PR 125): `internal/ui/markdowndetails.go`. `Gallery.Render` passes its own renderer to `ui.RenderWithDetails`, so images inside a block fit the narrower width.
- v0.14.3 is tagged with both.

## In progress

Nothing.

## Next steps

None.

## Gotchas

- glamour lays out the table. A loaded image is stood in for by a run of one private-use character, and U+034F marks where each row starts. The row marker sits directly before an image that starts a cell, because a space there lets the image wrap onto the next line.
- Cells are cut at the `─` and `┼` characters of the table's rule. A glamour style that changes them breaks the images without a compile error.
- glamour wraps table cells but cuts header cells off, so an image in a header can leave nothing to measure. Its width is then halved until it fits.
- An image in a very narrow column falls back to its alt text and address. Images in markdown links and on hosts other than GitHub are always text in pull requests.
- Splitting a body at details blocks means a reference link does not find a definition on the other side of a tag.
- Details blocks stop indenting when the content would be narrower than the narrowest wrap. Without that limit, one comment with 3000 nested blocks froze the screen for 21 seconds.
- Each section around a details block builds its own glamour renderer. Cache it by width if rendering feels slow.
