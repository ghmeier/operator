# CLAUDE.md

Guidance for Claude Code when working in this repository.

## What this is

Operator is a terminal board for monitoring work, written in Go with
[Bubble Tea](https://github.com/charmbracelet/bubbletea) and started with `opr`. Its first board
lists open pull requests across configured repositories and lets you read diffs, comment, and act
on them. Everything a person can vary lives in a configuration file, and features are plugins.

## Commands

```bash
make test                          # go test -race ./...
make install                       # builds to ~/.local/bin/opr, against the patched glamour in .build
python3 scripts/ship.py verify     # gofmt (fixes files), go vet, and go test -race on the packages the branch affects
python3 scripts/ship.py push       # push the branch without overwriting anyone's commits
python3 scripts/ship.py open-pr --title "<plain sentence>" --notes <file>   # push, then open a draft PR
./scripts/wait-for-ci.sh <number>  # block until CI is final (Bash run_in_background)
go test ./internal/plugin/ -run TestName   # one package or one test while iterating
go run . --config <file> --once    # print every board and exit; read-only
git tag v0.2.0 && git push origin v0.2.0   # release: builds binaries and updates the Homebrew tap
```

Never run a bare `go build ./...` or `go build .` in the repository: it writes an `operator`
binary into the working tree. Use `make install`, or pass `-o` with a path outside the
repository. `scripts/prepare-glamour.sh` writes `.build/`, a patched copy of glamour that
makes release binaries about 3 MB smaller; a glamour upgrade that breaks `scripts/glamour.patch`
fails that script and the CI build step, and the fix is to update the patch.

## Architecture

A plugin is a package that registers itself from `init()` and is switched on by the
`plugins` list in the configuration file. In `Setup(host)` it reads its own configuration
table and registers contributions; `docs/writing-a-plugin.md` describes each kind.

Where plugin code runs matters. `Board.Load`, each column `Fetch`, `Effect.Command`, and
`Feed.Poll` run on background goroutines. `Column.Load`, `Cell`, `Facet.Value`, `Action.Run`, and `Tool.Run` run on the
update loop and must return quickly. State shared between the two kinds needs a lock; prefer
putting what a cell needs on the row. `Selection.Data` is a copy and is safe anywhere.

A plugin that adds a column or action to another plugin's board checks
`host.Enabled("<plugin name>")` first, so it still starts when that plugin is switched off.
Rows are matched across plugins through the owning plugin's exported row type, for example
`row.(pullrequests.Row).PullRequest.HeadBranch`.

A provider is a data source behind a plugin and registers with the plugin that consumes it.

### Boundaries to keep

- Only a provider package runs the command-line tool of the service it wraps (such as `gh`
  or `claude`) or knows that service's API shapes and vocabulary. The plugin above it uses
  its own neutral types.
- `internal/plugin` and `internal/ui` know nothing about pull requests or any other plugin.
- A plugin may import another plugin's package only for its exported row and domain types,
  in order to add a column or an action to that plugin's board.
- Anything generic about a board (table layout, cursor, filtering, refresh) belongs in the
  host, so that every board gets it.

## Configuration

The top level holds `plugins`, `repositories`, `refresh_interval`, `images`, `[editor]`, and
`[mcp]`. `repositories` is there because several plugins share it; a plugin's own setting
replaces it entirely. It lists directories of clones and `owner/name` texts, and the host turns
each into an `owner/name` and, for a directory, a checkout before any plugin starts.
Every other table belongs to exactly one plugin or provider, which decodes it strictly
through `host.Section`. An unknown key or table is an error that names the file once.

- Never compile in a personal preference: a repository, organization, team, username,
  editor, or path. Add a setting, give it a neutral default, and document it in the starter
  file in `internal/config`, which `opr --reference` prints. The README covers only setup and everyday use.
- Credentials never go in the file or the code. Providers use the login of the tool they
  call, such as `gh`.
- A new setting gets a validation error in plain language that names the table and key, and
  a test for the accepted and rejected forms.

## Conventions

**Names.** Spelled out and descriptive, matching the surrounding code: `pullRequest`,
`repository`, `configurationPath`. No abbreviations and no invented shorthand.

**Comments.** Code has no comments by default, including doc comments on exported names.
Keep a comment only when it states what a reader could not learn from the code: surprising
behavior of an external tool or service that the code works around, a rule decided outside
the code, or a `TODO` with a ticket. If code needs explaining, rename or restructure it. The
comment judge from the `judges` plugin enforces this rubric on every edit.

**Changes.** Move code rather than rewrite it when restructuring. Export only what another
package uses. Prefer extending the host or an existing helper over adding a parallel one.

**Tests.**
- One invariant per test, named by subject and expected behavior, such as
  `TestFilterMenuTogglesTheRepositoryUnderTheCursor`. Separate arrange, act, and assert with
  blank lines, and assert against the fixture's own values, never a re-typed literal.
- A test earns its place by catching a realistic regression no other test catches. No
  negative twin unless the change alters that side of the condition; fold tests that differ
  only in inputs into one table-driven test.
- Shared setup goes in a small helper, or in `configtest` or `plugintest` when several
  packages need it.
- Host behavior is tested in `internal/plugin` with fake plugins and rows. Plugin tests drive
  the real host with a fake provider. Provider tests replace `shell.Run` and assert the exact
  command lines and the parsing of canned responses. Tests never call the network or the real `gh`.
- The test judge from the `judges` plugin reviews the tests a branch adds when its pull
  request is opened, and refuses the ones its rubric says to delete or merge.

**Verifying against real data.** `go run . --config <temporary file> --once` is read-only
and safe. Do not press keys that change real pull requests (`d`, `e`, `m`, `x`, posting a
comment, saving a description) while verifying; cover those with tests.

## Working here

- Plans, research, and handoffs are written with `apl` (the `agent-plan:apl` skill) into
  `.apl/`, named `<type>/<YYYY-MM-DD>-<slug>`.
- Worktrees are managed with [worktrunk](https://worktrunk.dev): `wt switch --create <branch>`.
- Larger work follows the `project-lead` skill, which delegates to the `implementer`,
  `refactorer`, and `code-reviewer` agents. The implementer verifies and pushes, the refactorer
  verifies and opens the pull request, and the lead waits on CI with `scripts/wait-for-ci.sh`.
- Open pull requests with `scripts/ship.py`, not `gh pr create`; a hook blocks the latter.
  A pull request title is a plain sentence with no prefix, and the body is the notes followed
  by the verify line.
- Commit messages and pull request descriptions are prose a reviewer skims: what changed
  and why, in plain language.
