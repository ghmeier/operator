package config

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const (
	defaultRefreshInterval = 3 * time.Minute
	defaultEditorName      = "VS Code"
)

var (
	defaultEditorCommand = []string{"code"}
	defaultPlugins       = []string{"pull_requests"}
)

type Editor struct {
	Name        string
	Command     []string
	TextCommand []string
}

type MCP struct {
	Address string
}

const (
	ImagesAuto = "auto"
	ImagesOff  = "off"
)

var loopbackHosts = []string{"127.0.0.1", "::1", "localhost"}

func IsLoopbackHost(host string) bool {
	return slices.Contains(loopbackHosts, strings.ToLower(host))
}

type File struct {
	Plugins         []string
	Repositories    []RepositoryEntry
	RefreshInterval time.Duration
	Editor          Editor
	MCP             MCP
	Images          string
	Directory       string

	sections map[string]map[string]any
}

type rawFile struct {
	Plugins         []string `toml:"plugins"`
	Repositories    any      `toml:"repositories"`
	RefreshInterval string   `toml:"refresh_interval"`
	Images          string   `toml:"images"`
	Editor          struct {
		Name        string `toml:"name"`
		Command     any    `toml:"command"`
		TextCommand any    `toml:"text_command"`
	} `toml:"editor"`
	MCP struct {
		Address string `toml:"address"`
	} `toml:"mcp"`
}

func ResolvePath(flagValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	if fromEnvironment := os.Getenv("OPR_CONFIG"); fromEnvironment != "" {
		return fromEnvironment, nil
	}
	if directory := os.Getenv("XDG_CONFIG_HOME"); directory != "" {
		return filepath.Join(directory, "opr", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "opr", "config.toml"), nil
}

func StateDirectory() (string, error) {
	stateHome := os.Getenv("XDG_STATE_HOME")
	if stateHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		stateHome = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(stateHome, "opr"), nil
}

func ExpandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, path[1:]), nil
}

func ResolveInDirectory(path, directory string) (string, error) {
	expanded, err := ExpandHome(path)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(expanded) {
		expanded = filepath.Join(directory, expanded)
	}
	return expanded, nil
}

func ResolveCommand(command []string, resolvePath func(path string) (string, error)) ([]string, error) {
	resolved := slices.Clone(command)
	if len(resolved) == 0 || !strings.Contains(resolved[0], "/") {
		return resolved, nil
	}
	program, err := resolvePath(resolved[0])
	if err != nil {
		return nil, fmt.Errorf("cannot resolve %q: %w", resolved[0], err)
	}
	resolved[0] = program
	return resolved, nil
}

func Load(path string) (*File, error) {
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no configuration file at %s; run opr --setup to create one and check the machine, or opr --init to only create one", path)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return Parse(path, string(text))
}

func Parse(path, text string) (*File, error) {
	file, err := parse(text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	file.Directory = filepath.Dir(path)
	return file, nil
}

func parse(text string) (*File, error) {
	var raw rawFile
	metadata, err := toml.Decode(text, &raw)
	if err != nil {
		return nil, err
	}
	everything, err := decodeTables(text)
	if err != nil {
		return nil, err
	}
	sections := map[string]map[string]any{}
	for name, value := range everything {
		if table, isTable := value.(map[string]any); isTable && name != "editor" && name != "mcp" {
			sections[name] = table
		}
	}
	for _, unknownKey := range metadata.Undecoded() {
		if _, isSection := sections[unknownKey[0]]; isSection {
			continue
		}
		if len(unknownKey) > 1 && unknownKey[0] == "repositories" {
			continue
		}
		if slices.Equal(unknownKey[:min(len(unknownKey), 2)], []string{"editor", "command"}) {
			continue
		}
		return nil, fmt.Errorf("unknown key %q; %s", unknownKey.String(), unknownKeyAdvice(unknownKey))
	}
	file, err := validate(raw)
	if err != nil {
		return nil, err
	}
	file.sections = sections
	return file, nil
}

func RenamedPluginHint(name string) string {
	if name == "watcher" {
		return ". [watcher] is now [operator]; run opr once to update the file."
	}
	return ""
}

func (file *File) RejectUnknownSections(known ...string) error {
	for _, name := range slices.Sorted(maps.Keys(file.sections)) {
		if !slices.Contains(known, name) {
			return fmt.Errorf("unknown section [%s]; known sections: editor, mcp, %s%s", name, strings.Join(known, ", "), RenamedPluginHint(name))
		}
	}
	return nil
}

func (file *File) Section(name string, target any) error {
	table, present := file.sections[name]
	if !present {
		return nil
	}
	// toml reports unread keys only for text it decoded, so the table is decoded from its own text.
	var encoded bytes.Buffer
	if err := toml.NewEncoder(&encoded).Encode(table); err != nil {
		return fmt.Errorf("[%s] %w", name, err)
	}
	metadata, err := toml.Decode(encoded.String(), target)
	if err != nil {
		return fmt.Errorf("[%s] %w", name, err)
	}
	if undecoded := metadata.Undecoded(); len(undecoded) > 0 {
		return fmt.Errorf("[%s] unknown key %q; %s", name, undecoded[0].String(), unknownKeyAdvice(undecoded[0]))
	}
	return nil
}

func unknownKeyAdvice(key toml.Key) string {
	switch key[len(key)-1] {
	case "repositories":
		return "if you mean the shared repositories, write it above the first [table]"
	case "clone_root":
		return "clone_root is read only under [pull_requests] and [requests]; to use your clones, list their directories in repositories above the first [table]"
	}
	return "check its spelling"
}

func editorCommandFrom(key string, value any, fallback []string) ([]string, error) {
	var command []string
	switch typed := value.(type) {
	case nil:
		return fallback, nil
	case string:
		command = []string{typed}
	case []any:
		for _, element := range typed {
			text, isText := element.(string)
			if !isText {
				return nil, fmt.Errorf("[editor] %s must contain only strings, found %v", key, element)
			}
			command = append(command, text)
		}
	default:
		return nil, fmt.Errorf("[editor] %s must be a string or a list of strings, not %v", key, value)
	}
	if len(command) == 0 || command[0] == "" {
		return nil, fmt.Errorf("[editor] %s needs an executable as its first element", key)
	}
	return command, nil
}

func validateMCPAddress(address string) error {
	if address == "" {
		return nil
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("[mcp] address %q must be a host and a port, such as \"127.0.0.1:7341\"", address)
	}
	if !IsLoopbackHost(host) {
		return fmt.Errorf("[mcp] address %q must use 127.0.0.1, ::1, or localhost, because the tools are served on this machine only", address)
	}
	if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
		return fmt.Errorf("[mcp] address %q needs a port from 1 to 65535, such as \"127.0.0.1:7341\"", address)
	}
	return nil
}

func validate(raw rawFile) (*File, error) {
	editorCommand, err := editorCommandFrom("command", raw.Editor.Command, defaultEditorCommand)
	if err != nil {
		return nil, err
	}
	textCommand, err := editorCommandFrom("text_command", raw.Editor.TextCommand, nil)
	if err != nil {
		return nil, err
	}
	if err := validateMCPAddress(raw.MCP.Address); err != nil {
		return nil, err
	}
	repositories, err := repositoriesFrom(raw.Repositories)
	if err != nil {
		return nil, err
	}
	images := cmp.Or(raw.Images, ImagesAuto)
	if images != ImagesAuto && images != ImagesOff {
		return nil, fmt.Errorf(`images %q must be "auto" or "off"`, raw.Images)
	}
	result := &File{
		Images:          images,
		MCP:             MCP{Address: raw.MCP.Address},
		Plugins:         raw.Plugins,
		Repositories:    repositories,
		RefreshInterval: defaultRefreshInterval,
		Editor: Editor{
			Name:        cmp.Or(raw.Editor.Name, defaultEditorName),
			Command:     editorCommand,
			TextCommand: textCommand,
		},
	}
	if raw.Plugins == nil {
		result.Plugins = defaultPlugins
	}
	if raw.RefreshInterval != "" {
		interval, err := time.ParseDuration(raw.RefreshInterval)
		if err != nil {
			return nil, fmt.Errorf(`refresh_interval %q is not a duration such as "90s" or "5m"`, raw.RefreshInterval)
		}
		if interval < time.Second {
			return nil, fmt.Errorf("refresh_interval %q must be at least one second", raw.RefreshInterval)
		}
		result.RefreshInterval = interval
	}
	return result, nil
}

const starterConfiguration = `# Configuration for operator, a board of open pull requests.

# Which parts of the board to show: "pull_requests", and optionally "requests", "agent_plans",
# "agent_sessions", "workflows", "events", and "operator".
plugins = ["pull_requests"]
# plugins = ["pull_requests", "requests", "agent_plans", "agent_sessions", "workflows", "events", "operator"]

# The repositories you work on. An entry that starts with "~", "/", "./", or "../" is the directory of a
# clone, and the clone's upstream remote, or else its origin remote, says which repository it is. A table
# with path and remote names another remote to use. Any other entry is "owner/name", for a repository you
# have not cloned. A relative path is from the directory of this file, and a directory that cannot be used
# is left out, which opr --setup explains. The pull_requests board, the workflows boards, the GitHub issues
# of requests, and the documents of agent_plans use this list unless their own table says otherwise. Keep it
# above the first [table]: TOML gives a key written below a table to that table.
repositories = ["your-organization/your-repository"]
# repositories = [
#   "~/git/your-repository",
#   { path = "~/work/another-repository", remote = "company" },
#   "your-organization/not-cloned",
# ]

# How often the board refreshes itself, as a Go duration such as "90s" or "5m", at least "1s".
refresh_interval = "3m"

# Whether images in descriptions, comments, and documents are drawn inside the text: "auto" draws
# them in a terminal that supports it (kitty or ghostty, not through tmux or ssh); "off" shows
# every image as its alt text and address. Only images from GitHub attachments and local
# documents are ever fetched. Default "auto".
images = "auto"

# Where operator serves its tools to Claude Code and other agents, on this machine only. Default "", off.
# The host must be 127.0.0.1, ::1, or localhost, with a port. With agent_sessions on, opr --setup
# offers to add it to those of its providers that you have. To add it by hand:
#   claude mcp add --transport http --scope user opr http://127.0.0.1:7341/mcp
#   codex mcp add opr --url http://127.0.0.1:7341/mcp
# [mcp]
# address = "127.0.0.1:7341"

# The editor the "v" key opens a pull request's worktree in.
[editor]
name = "VS Code"   # shown in the help line
command = "code"
# The command may also be a list: the executable followed by its arguments. A single string is
# always one executable, even if it contains spaces.
# command = ["code", "--reuse-window"]
# Where comments, reviews, and descriptions are written. Leave it out to hand the terminal to $VISUAL or
# $EDITOR. A command runs beside operator instead, with the file's path added at the end; operator stays
# usable and reads the file when the command exits. For a kitty split, which needs these lines in kitty.conf
# and works in kitty's Splits layout:
#   allow_remote_control socket-only
#   listen_on unix:/tmp/kitty
# text_command = ["kitty", "@", "launch", "--type=window", "--location=vsplit", "--cwd=current", "--wait-for-child-to-exit", "nvim"]

[pull_requests]
# Where pull requests come from. Only "github" is supported today. The settings for the
# provider live in the table named after it, below.
provider = "github"

# Where this board expects the clone of a repository that has no directory in the list at the top, as
# <clone_root>/<repository name>. Default "~/git".
# clone_root = "~/git"

# The order of the board, as tiers from first to last: "my_drafts", "my_awaiting_review",
# "my_reviewed", "review_requested", "others", and "others_drafts". A pull request is placed in
# the first listed tier it fits, and one that fits none comes last. Within a tier, and when the
# list is empty, pull requests are in order of last update. A pull request stacked on another
# one follows its parent either way.
# order = ["my_drafts", "my_awaiting_review", "my_reviewed", "review_requested", "others", "others_drafts"]

# The tiers whose pull requests agents may change through opr's tools, which is the hard limit for
# every agent. The tiers are the same as for order, but here a pull request counts when it fits any
# of them. An empty list lets agents change nothing. Widen it by adding tiers, such as "others".
# agent_tiers = ["my_drafts", "my_awaiting_review", "my_reviewed"]

# The columns to draw, by header and in this order. Left out, every column is drawn. Every board
# has these two keys in its own table. Columns that are not listed still load their data.
# columns = ["#", "Title", "State", "Review requested", "Updated"]

# The filters to show in the line above the board, by title. Left out, all are shown. The
# filter menu (f) always lists every filter.
# filters = ["Repositories", "Labels"]

[github]
# The repositories of the pull request board, in place of the whole list at the top.
# repositories = ["your-organization/your-repository"]

# Optional. When set, the "t" key lists this team and its members to request a review from, and
# the board marks pull requests that are waiting on the team. Listing members needs gh to have
# the read:org scope.
# review_team = "engineering"

# Optional. GitHub search qualifiers that narrow the open pull requests listed in each repository,
# such as "author:@me". Without it, the board lists the 100 most recently updated open pull
# requests of each repository, which in a busy repository can leave out the ones you care about.
# search = "author:@me"

# Optional. Commit statuses the CI marks leave out, such as one that stays pending until a review.
# ignored_statuses = ["approvals"]

# Only read when "requests" is in the plugins list above. Adds a tab of requests, which are the bugs,
# features, and projects you might start a plan for, read from your trackers.
# [requests]
# Where requests come from: "github_issues", "shortcut", or both. Default ["github_issues"].
# providers = ["github_issues", "shortcut"]
# Work on a request starts in its repository's directory in the list at the top, or else in
# <clone_root>/<repository name>. Default "~/git".
# clone_root = "~/git"

# What each provider lists: one or more sources, each a repository with its own search, usually a
# Shortcut team or a label. A request that several sources find is listed once, under the first.
# While "requests" is in plugins, the tables of a provider that is not in providers must be removed or
# commented out, or opr stops with "unknown section".

# The open issues of a GitHub repository, read with the login of gh. At most 200 for each source.
# Without any source, the issues of every repository in the list at the top are listed. Sources
# replace that list entirely.
# [[github_issues.sources]]
# repository = "your-organization/your-repository"   # required, "owner/name"
# search = "label:bug"                               # optional GitHub search qualifiers

# Shortcut stories, read with the short program: npm install -g @shortcut-cli/shortcut-cli, then
# short install. At most 250 for each source.
# [[shortcut.sources]]
# repository = "your-organization/your-repository"   # required: where work on these stories starts
# search = "team:your-team !is:done"                 # default "!is:done !is:archived"

# Only read when "agent_plans" is in the plugins list above.
# [agent_plans]
# Local checkouts whose apl documents (plans, research, handoffs) are listed, in place of the
# repositories at the top. Without it, each directory in the list at the top is listed if it has a
# .apl directory, and opr --setup says which have none.
# Each checkout named here must contain a .apl directory, and no two may share a directory name.
# A leading ~ is your home directory, and a relative path is from the directory of this file.
# repositories = ["~/git/your-repository"]
# Where documents come from: "apl", which runs apl, or "external", which runs command. Default "apl".
# With "external" the checkouts need no .apl directory, and docs/connecting-an-agent.md in operator's
# repository describes what the program named by command must do. command is required with "external"
# and not allowed with "apl".
# documents = "external"
# command = ["~/bin/agents", "docs"]
# Where account names come from. Commit authors on the docs branch are turned into the accounts
# the pull request board shows; an author the provider cannot match shows the name git records.
# Only "github" is supported today; it uses the login of gh. Default "github".
# provider = "github"

# Only read when "agent_sessions" is in the plugins list above. Adds a board of every live session, a 🤖 mark
# to the State column of the pull request board, and the "c" key, which writes a message in your editor and
# sends it to the session.
# The agent plans and requests boards get the same when they are on.
# [agent_sessions]
# Where sessions come from, in order: every listed provider's sessions show on the boards, a message
# goes to the provider of its session, and start_session starts a session with the first one.
# "claude", "codex", "pi", "antigravity" and "external" are supported. Built-in sessions are listed and messaged
# through ase (https://github.com/ghmeier/agent-session), so run ase setup. An idle Codex, Pi or Antigravity
# session reads messages with your next prompt there. Leave it out to use every supported provider whose program is installed. The older single-name key, provider = "claude", still works
# but cannot be set together with providers.
# providers = ["claude", "codex"]
# The "external" provider is a program of your own that lists sessions, sends them messages, and
# starts them; docs/connecting-an-agent.md in operator's repository describes what it must do. Setting
# command adds it to the default providers.
# command = ["~/bin/agents"]
# The command that opens a new terminal window or tab for a session that the start_session tool starts.
# operator adds the session's command line at the end and replaces {directory} in any argument with the
# session's checkout. The command must return once the window or tab is open, not run until the
# session ends; operator stops it after two minutes. Leave it out to turn start_session off. For a kitty
# tab (needs the kitty.conf lines under [editor] above; use your own shell in place of /bin/zsh):
# window_command = ["kitty", "@", "launch", "--type=tab", "--cwd={directory}", "/bin/zsh", "-lic", "exec \"$@\"", "zsh"]
# Make "c" open a live chat with a session, in place of your editor, for sessions of a provider that
# can follow a conversation; today that is "external", and docs/connecting-an-agent.md describes its
# watch command. Sessions of other providers still open your editor. Default false.
# chat = false
# What marks a pull request, document, or request that has a session. Empty leaves only the ⚡ of a busy session and
# the ❗ of one that waits for you. Default "🤖".
# mark = "🤖"
# The columns and filters of the sessions board, as in [pull_requests].
# columns = ["Session", "Status", "Active", "Mentions"]
# filters = ["Repositories", "Status"]

# Only read when "operator" is in the plugins list above. Needs [mcp] address above, because the
# operator agent reads the board through opr's tools. It wakes an agent when a pull request's CI fails, a
# conflict appears, or changes are requested, to message the session working on it, and to turn on
# auto-merge for your approved pull requests. It never marks a pull request ready or merges it; when
# you have to decide or do something, it raises a to-do on its own tab, which is saved across restarts.
# It keeps to-dos there for itself and for sessions it waits on too.
# [operator]
# Where the agent comes from: "claude", "codex", "pi", "antigravity" or "external"; each uses the login of its own command. A list, such
# as ["claude", "codex"], is tried in order: when the provider answering reaches its usage limit, the
# next one answers the same wake, and the first answers again once its limit resets. Names must be
# supported and listed once.
# With "events" in plugins, every turn starts a new conversation, and the agent is given its to-dos, the
# live sessions, its recent turns, and the history of what the turn is about. Without it, Claude and Codex
# keep their conversations. Pi, Antigravity and external commands always start fresh.
# provider = "claude"
# For external, set command = ["my-agent", "--print"]. It reads a prompt on stdin.
# Configure the opr MCP server in Pi, Antigravity or your external harness before use.
# The model that runs each turn, passed to every provider in the list. Leaving it out uses each
# provider's default. For external commands set the model in command instead.
# model = "sonnet"
# How hard the model thinks: "low", "medium", "high", "xhigh", or "max". Empty passes no flag, which
# leaves it to the provider. Omit effort for Antigravity and external commands. Pi supports up to xhigh.
# effort = ""
# The pull request tiers the operator agent acts on and wakes for; see agent_tiers above for the names.
# A pull request outside them is only read, and its events do not wake the operator agent. Agents are
# held to agent_tiers whatever this says, so a tier here that agent_tiers lacks cannot be acted on.
# tiers = ["my_drafts", "my_awaiting_review", "my_reviewed"]
# The operator agent wakes for every event that boards and plugins report, except its own and those
# listed here. Each entry is a table with a board, a kind, or both; a missing one matches everything.
# The default ignores a pull request opening, leaving, and closing, and every event of the requests
# board, because anyone can open an issue on a public repository. Setting it replaces the default, and
# an empty list ignores nothing. The operator agent's to-dos report operator_todo,
# operator_todo_resolved, and operator_todo_done, and only operator_todo_done wakes it.
# Some workflow runs are not worth a turn of their own: one that started, unless a person started it by
# hand, and one that succeeded after a schedule or a pull request started it. The agent is told of them
# in the next turn that something else starts.
# The pull_requests board reports opened, left, merged, closed, ci_failed, ci_passed, approved,
# changes_requested, conflict, conflict_resolved, ready_for_review, converted_to_draft,
# review_requested, auto_merge_enabled, auto_merge_disabled, commented, reviewed, and pushed. The
# workflows board reports run_started, run_succeeded, run_failed, and run_cancelled. The agent_sessions
# board reports session_reply, and session_blocked when a session stops to wait for you.
# ignored_events = [
#   { board = "pull_requests", kind = "opened" },
#   { board = "pull_requests", kind = "left" },
#   { board = "pull_requests", kind = "closed" },
#   { board = "requests", kind = "opened" },
#   { board = "requests", kind = "closed" },
#   { board = "requests", kind = "status_changed" },
# ]
# At most this many turns start in an hour, at least 1. Events wait for the next turn after that.
# max_turns_per_hour = 30
# A file of more instructions, after the operator agent's own and before instructions below. A leading ~
# is your home directory, and a relative path is from the directory of this file. It must exist at
# startup, and it is read again at the start of every turn, so edits apply without a restart.
# instructions_file = ""
# Added to the operator agent's own instructions.
# instructions = ""

# Only read when "events" is in the plugins list above. The events board and the search_events tool
# read a history that is kept in a SQLite file, so it survives restarts and is shared by every opr
# that uses the same file.
# [events]
# Where the history is kept. A leading ~ is your home directory, and a relative path is from the
# directory of this file. Leave it out or empty to use $XDG_STATE_HOME/opr/events.db, or
# ~/.local/state/opr/events.db when XDG_STATE_HOME is not set. Its directory is created if missing.
# database = ""
# Events older than this many days are deleted when the history is first used and once a day
# after. 0 keeps them forever.
# keep_days = 30

# Only read when "workflows" is in the plugins list above. Every section is drawn side by side
# in one tab titled "Workflows".
# [workflows]
# Where runs come from. Only "github" is supported today; it uses the login of gh.
# provider = "github"
# The repositories of these boards, in place of the whole list at the top. A section can use its own
# list.
# repositories = ["your-organization/your-repository", "your-organization/another-repository"]
# How often a runs or merge queue section reloads while something in it is in progress, so that
# running workflows stay current. Otherwise the sections reload at the refresh_interval above, and
# so do sections of tabs that are not on screen. A Go duration, at least 1s; leave it out to use
# the refresh_interval above.
# refresh_interval = "30s"
# Workflows an agent may start through opr's tools, by name or file name, in any of the
# repositories above. Empty, the default, allows none.
# agent_workflows = []
#
# With no sections, one tab titled "Recent runs" lists every recent run.
#
# [[workflows.sections]]
# title = "Deploys"                  # required, and different for each section
# kind = "runs"                      # "runs" (the default) lists runs; "workflows" lists workflows;
#                                    # "merge_queue" lists queued pull requests
# workflows = ["Deploy", "deploy.yaml"]   # a workflow's name or its file name; empty means all
# status = ["queued", "running"]     # runs only: queued, running, succeeded, failed, cancelled
# trigger = ["push"]                 # push, pull_request, schedule, manual, merge_queue
# repositories = ["your-organization/your-repository"]   # replaces the list above for this section
# limit = 20                         # runs only: recent runs per named workflow, or per repository
#                                    # when no workflows are named; 1 to 100
# columns = ["Workflow", "Status", "Started"]   # the columns to draw, in this order; default: all
#
# [[workflows.sections]]
# title = "CI"
# workflows = ["Checks"]
# trigger = ["pull_request"]
#
# [[workflows.sections]]
# title = "Scheduled"
# kind = "workflows"
# trigger = ["schedule"]
#
# A workflows section lists the workflows themselves. Press x on one that accepts manual runs to
# fill in its inputs and start it, after a confirmation.
# [[workflows.sections]]
# title = "Run command"
# kind = "workflows"
# workflows = ["Run Command"]
#
# A merge queue section takes only a title and, optionally, repositories.
# [[workflows.sections]]
# title = "Merge queue"
# kind = "merge_queue"

# Only read when "tickets" is in the plugins list above. It is the example plugin from
# docs/writing-a-plugin.md, which lists made-up tickets to show how a plugin is written.
# [tickets]
# Where a ticket's link points; the ticket's identifier is added at the end. Must start with
# "https://" or "http://". Default "https://tickets.example.com/browse/".
# url_prefix = "https://tickets.example.com/browse/"
`

func Starter() string { return starterConfiguration }

var ErrAlreadyExists = errors.New("already exists; not overwriting it")

func WriteStarter(path string) error {
	return Create(path, starterConfiguration)
}

func Create(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s %w", path, ErrAlreadyExists)
	}
	if err != nil {
		return err
	}
	_, err = file.WriteString(text)
	return cmp.Or(err, file.Close())
}
