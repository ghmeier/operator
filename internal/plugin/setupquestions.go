package plugin

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ghmeier/operator/internal/config"
)

type openedConfiguration struct {
	path  string
	text  string
	isNew bool
	file  *config.File
}

func openConfiguration(path string) (openedConfiguration, error) {
	opened := openedConfiguration{path: path, text: config.Starter()}
	_, err := os.Lstat(path)
	opened.isNew = errors.Is(err, fs.ErrNotExist)
	if !opened.isNew {
		content, err := os.ReadFile(path)
		if err != nil {
			return opened, err
		}
		opened.text = string(content)
	}
	opened.file, err = config.Parse(path, opened.text)
	return opened, err
}

func askSetupQuestions(streams SetupStreams, opened openedConfiguration, available []Plugin) (ends, problems bool) {
	out := streams.Output
	note := ""
	if opened.isNew {
		note = " (not written yet)"
	}
	writeConfigurationPath(out, opened.path, note)

	wanted, offered := askPlugins(streams, available, opened.file.Plugins)
	var changes config.Changes
	var needingToolServer []string
	readsRepositories := false
	for _, plugin := range available {
		described, ok := plugin.(Described)
		if !ok || !slices.Contains(wanted, plugin.Name()) {
			continue
		}
		description := described.Description()
		readsRepositories = readsRepositories || description.ReadsRepositories
		if description.UsesToolServer {
			needingToolServer = append(needingToolServer, plugin.Name())
		}
	}
	if readsRepositories {
		changes.Repositories = askRepositories(streams, opened.file)
	}
	if len(needingToolServer) > 0 && opened.file.MCP.Address == "" {
		changes.MCPAddress = recommendedMCPAddress
	}
	if opened.isNew || !slices.Equal(wanted, opened.file.Plugins) {
		changes.Plugins = wanted
	}
	if changes.Plugins == nil && len(changes.Repositories) == 0 && changes.MCPAddress == "" {
		if offered || readsRepositories {
			fmt.Fprintln(out)
		}
		return false, false
	}

	writeChanges(out, opened, changes, needingToolServer)
	return writeConfiguration(streams, opened, changes)
}

func writeChanges(out io.Writer, opened openedConfiguration, changes config.Changes, needingToolServer []string) {
	var before []string
	if !opened.isNew {
		before = opened.file.Plugins
	}
	without := func(names, excluded []string) []string {
		return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return slices.Contains(excluded, name) })
	}
	fmt.Fprintln(out)
	if changes.Plugins != nil {
		if added := without(changes.Plugins, before); len(added) > 0 {
			fmt.Fprintln(out, "Turn on: "+strings.Join(added, ", "))
		}
		if removed := without(before, changes.Plugins); len(removed) > 0 {
			fmt.Fprintln(out, "Turn off: "+strings.Join(removed, ", "))
		}
	}
	if !opened.isNew && slices.ContainsFunc(opened.file.Repositories, isPlaceholder) && len(opened.file.Repositories) == 1 {
		fmt.Fprintln(out, "Remove the example repository: "+config.PlaceholderRepository)
	}
	if len(changes.Repositories) > 0 {
		fmt.Fprintln(out, "Add repositories: "+strings.Join(changes.Repositories, ", "))
	}
	if changes.MCPAddress != "" {
		needs := "needs"
		if len(needingToolServer) > 1 {
			needs = "need"
		}
		fmt.Fprintf(out, "Set [mcp] address to %q, which %s %s\n", changes.MCPAddress, strings.Join(needingToolServer, " and "), needs)
	}
}

func isPlaceholder(entry config.RepositoryEntry) bool {
	return entry.Name == config.PlaceholderRepository
}

func writeConfiguration(streams SetupStreams, opened openedConfiguration, changes config.Changes) (ends, problems bool) {
	out := streams.Output
	edited, err := config.Edit(opened.text, changes)
	if err != nil {
		if opened.isNew {
			writeFindings(out, problemFindings(err))
			return true, true
		}
		fmt.Fprintf(out, "Could not edit %s safely (%v). Put this in it yourself:\n", opened.path, err)
		writeIndented(out, changes.Lines())
		fmt.Fprintln(out)
		return false, false
	}
	if !confirm(streams, fmt.Sprintf("Write this to %s?", opened.path), true) {
		fmt.Fprintln(out, "Nothing was written.")
		if !opened.isNew {
			fmt.Fprintln(out)
		}
		return opened.isNew, false
	}

	if opened.isNew {
		err = config.Create(opened.path, edited)
	} else {
		err = overwriteUnchanged(opened.path, opened.text, edited)
	}
	switch {
	case errors.Is(err, config.ErrAlreadyExists) || errors.Is(err, errChangedMeanwhile):
		fmt.Fprintf(out, "%s changed while setup was asking, so nothing was written. Run opr --setup again.\n", opened.path)
		return true, true
	case err != nil:
		writeFindings(out, problemFindings(err))
		return true, true
	}
	if changes.MCPAddress != "" {
		fmt.Fprintln(out, "To let Claude Code use opr's tools, run: "+claudeCodeCommand(changes.MCPAddress))
	}
	fmt.Fprintln(out)
	return false, false
}

var errChangedMeanwhile = errors.New("the file changed")

func overwriteUnchanged(path, previous, content string) error {
	// People link this file from a dotfiles repository, and the link has to stay.
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	current, err := os.ReadFile(resolved)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, []byte(previous)) {
		return errChangedMeanwhile
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return err
	}
	return replaceFile(resolved, []byte(content), info.Mode().Perm())
}

func askPlugins(streams SetupStreams, available []Plugin, listed []string) (wanted []string, offered bool) {
	position := func(plugin Plugin) int {
		if index := slices.Index(listed, plugin.Name()); index >= 0 {
			return index
		}
		return len(listed)
	}
	inFileOrder := slices.Clone(available)
	slices.SortStableFunc(inFileOrder, func(first, second Plugin) int { return cmp.Compare(position(first), position(second)) })
	var names, adds []string
	width := 0
	for _, plugin := range inFileOrder {
		if described, ok := plugin.(Described); ok && !described.Description().Example {
			names = append(names, plugin.Name())
			adds = append(adds, described.Description().Adds)
			width = max(width, len(plugin.Name()))
		}
	}
	ticked := map[string]bool{}
	for _, name := range listed {
		ticked[name] = true
	}

	for len(names) > 0 {
		fmt.Fprintln(streams.Output, "What should opr show?")
		for index, name := range names {
			mark := " "
			if ticked[name] {
				mark = "x"
			}
			fmt.Fprintf(streams.Output, "  %d [%s] %-*s   %s\n", index+1, mark, width, name, adds[index])
		}
		answer, _ := ask(streams, "Type numbers to switch them on or off, or press enter to go on: ")
		if answer == "" {
			break
		}
		numbers, ok := numbersUpTo(answer, len(names))
		if !ok {
			fmt.Fprintf(streams.Output, "Type numbers from 1 to %d, separated by spaces or commas.\n", len(names))
			continue
		}
		for _, number := range numbers {
			ticked[names[number-1]] = !ticked[names[number-1]]
		}
	}

	wanted = []string{}
	for _, name := range listed {
		if ticked[name] || !slices.Contains(names, name) {
			wanted = append(wanted, name)
		}
	}
	for _, name := range names {
		if ticked[name] && !slices.Contains(listed, name) {
			wanted = append(wanted, name)
		}
	}
	return wanted, len(names) > 0
}

func numbersUpTo(answer string, highest int) ([]int, bool) {
	var numbers []int
	for _, field := range strings.FieldsFunc(answer, func(character rune) bool { return character == ',' || character == ' ' || character == '\t' }) {
		number, err := strconv.Atoi(field)
		if err != nil || number < 1 || number > highest {
			return nil, false
		}
		numbers = append(numbers, number)
	}
	return numbers, len(numbers) > 0
}

func askRepositories(streams SetupStreams, file *config.File) []string {
	out := streams.Output
	entries := slices.DeleteFunc(slices.Clone(file.Repositories), isPlaceholder)
	host := &Host{file: file}
	_ = host.readRepositories(entries)
	listed := host.Repositories()

	fmt.Fprintln(out)
	if len(entries) > 0 {
		fmt.Fprintln(out, "Repositories in the file:")
		for _, entry := range entries {
			fmt.Fprintln(out, "  "+entry.Written())
		}
	}
	var added []string
	for {
		answer, _ := ask(streams, "Add a repository: the directory of a clone, or owner/name (enter to go on): ")
		if answer == "" {
			return added
		}
		entry, name, description, ok := host.readTypedRepository(answer)
		switch {
		case !ok:
			fmt.Fprintln(out, "  "+description)
		case slices.ContainsFunc(listed, func(other string) bool { return strings.EqualFold(other, name) }):
			fmt.Fprintf(out, "  %s is listed already\n", name)
		default:
			fmt.Fprintln(out, "  "+description)
			listed = append(listed, name)
			added = append(added, entry)
		}
	}
}

func (host *Host) readTypedRepository(answer string) (entry, name, description string, ok bool) {
	if answer != "." && answer != ".." {
		parsed, err := config.RepositoryFromText(answer)
		if err != nil {
			return "", "", err.Error(), false
		}
		if parsed.Directory == "" {
			return answer, answer, answer + ", without a clone", true
		}
	}
	directory, err := directoryToList(answer)
	if err != nil {
		return "", "", err.Error(), false
	}
	repository, leftOut := host.readDirectory(config.RepositoryEntry{Directory: directory})
	if leftOut != nil {
		return "", "", fmt.Sprintf("%s cannot be used: %s. %s", directory, leftOut.reason, leftOut.fix), false
	}
	return directory, repository.name, directory + " is " + repository.name, true
}

func directoryToList(typed string) (string, error) {
	expanded, err := config.ExpandHome(typed)
	if err != nil {
		return "", err
	}
	absolute, err := filepath.Abs(expanded)
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return absolute, nil
	}
	inside, err := filepath.Rel(home, absolute)
	switch {
	case err != nil || !filepath.IsLocal(inside):
		return absolute, nil
	case inside == ".":
		return "~", nil
	}
	return "~/" + filepath.ToSlash(inside), nil
}
