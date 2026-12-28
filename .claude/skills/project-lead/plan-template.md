---
title: [Feature name]
status: active
last_pr:
next_step: [One line]
---
# Implementation Plan: [Feature name]

## Goal

[What a user can do afterwards.]

## Approach

[The design in terms of contributions (board, column, action, screen, facet, provider), with the exact TOML
for each configuration table and its neutral defaults. For a new plugin or provider, answer: which boards it
adds and which existing boards it extends; the row's stable key and how it matches rows on another plugin's
board; how it authenticates without a credential in the file; whether the host needs anything new.]

## PRs

### PR 1: [Name]
- **Branch:** `name` (from `main`)
- **Scope:** [What changes]
- **Key files:** `path/to/file.go`
- **Follow:** [The existing code to copy]
- **Tests:** [Behavior to cover]
- **Done when:** [Acceptance criteria, including a read-only `--once` run where it applies]

## Risks and open decisions

## Review Patterns

[What earlier PRs taught that later ones need]
