package plugin

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/repositoryname"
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
		answered := askRepositories(streams, opened.file)
		changes.Repositories, changes.Replacements = answered.added, answered.replaced
		if !answered.any {
			writeNothingWithoutRepositories(out, opened.file, available, wanted)
		}
	}
	if len(wanted) == 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, "Nothing is ticked, so opr will have nothing to show.")
	}
	if len(needingToolServer) > 0 && opened.file.MCP.Address == "" {
		changes.MCPAddress = recommendedMCPAddress
	}
	if opened.isNew || !slices.Equal(wanted, opened.file.Plugins) {
		changes.Plugins = wanted
	}
	if changes.Plugins == nil && len(changes.Repositories) == 0 && len(changes.Replacements) == 0 && changes.MCPAddress == "" {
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
	for _, replacement := range changes.Replacements {
		fmt.Fprintf(out, "Use the clone for %s: %s\n", replacement.From, replacement.To)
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
		writeByHand(out, fmt.Sprintf("Could not edit %s safely (%v).", opened.path, err), changes)
		return false, false
	}
	written := opened.path
	if !opened.isNew {
		if resolved, err := filepath.EvalSymlinks(opened.path); err == nil {
			written = resolved
		}
		if err := unwritable(written); err != nil {
			writeByHand(out, fmt.Sprintf("%s cannot be written: %v.", written, err), changes)
			return false, false
		}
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
		// The path in the error is that of a temporary file.
		var pathError *fs.PathError
		if errors.As(err, &pathError) {
			err = pathError.Err
		}
		writeByHand(out, fmt.Sprintf("%s could not be written: %v.", written, err), changes)
		return true, true
	}
	if changes.MCPAddress != "" {
		fmt.Fprintln(out, "To let Claude Code use opr's tools, run: "+claudeCodeCommand(changes.MCPAddress))
	}
	fmt.Fprintln(out)
	return false, false
}

func writeByHand(out io.Writer, why string, changes config.Changes) {
	fmt.Fprintln(out, why+" Change it yourself:")
	writeIndented(out, changes.Lines())
	fmt.Fprintln(out)
}

func unwritable(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	// Opening a file for writing succeeds for root whatever its mode says.
	if info.Mode().Perm()&0o222 == 0 {
		return errors.New("it is read-only")
	}
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	return file.Close()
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

func writeNothingWithoutRepositories(out io.Writer, file *config.File, available []Plugin, wanted []string) {
	var names []string
	for _, plugin := range available {
		described, ok := plugin.(Described)
		if ok && slices.Contains(wanted, plugin.Name()) && described.Description().ReadsRepositories && !listsItsOwnRepositories(file, plugin) {
			names = append(names, plugin.Name())
		}
	}
	if len(names) == 0 {
		return
	}
	has, their := "has", "its"
	if len(names) > 1 {
		has, their = "have", "their"
	}
	fmt.Fprintln(out)
	fmt.Fprintf(out, "No repository is listed, so %s %s nothing to show unless %s own settings name one. Run opr --setup again to add one.\n", strings.Join(names, " and "), has, their)
}

func listsItsOwnRepositories(file *config.File, plugin Plugin) bool {
	tables := []string{plugin.Name()}
	if using, ok := plugin.(UsingProviderTables); ok {
		tables = append(tables, using.ProviderTables()...)
	}
	return slices.ContainsFunc(tables, func(name string) bool {
		var table map[string]any
		return file.Section(name, &table) == nil && table["repositories"] != nil
	})
}

type answeredRepositories struct {
	added    []string
	replaced []config.Replacement
	any      bool
}

func askRepositories(streams SetupStreams, file *config.File) answeredRepositories {
	out := streams.Output
	entries := slices.DeleteFunc(slices.Clone(file.Repositories), isPlaceholder)
	host := &Host{file: file}
	_ = host.readRepositories(entries)
	listed := slices.Clone(host.repositories)

	fmt.Fprintln(out)
	if len(entries) > 0 {
		fmt.Fprintln(out, "Repositories in the file:")
		for _, entry := range entries {
			fmt.Fprintln(out, "  "+entry.Written())
		}
	}
	answered := answeredRepositories{}
	for {
		typed, _ := ask(streams, "Add a repository: the directory of a clone, or owner/name (enter to go on): ")
		if typed == "" {
			answered.any = len(entries) > 0 || len(answered.added) > 0
			return answered
		}
		repository, rejection := host.readTypedRepository(cleanedAnswer(typed))
		if rejection != "" {
			fmt.Fprintln(out, "  "+rejection)
			continue
		}
		index := slices.IndexFunc(listed, func(other sharedRepository) bool { return strings.EqualFold(other.name, repository.name) })
		switch {
		case index < 0:
			listed = append(listed, repository)
			answered.added = append(answered.added, repository.written)
		case repository.directory == "" || listed[index].directory != "":
			fmt.Fprintf(out, "  %s is listed already\n", repository.name)
			continue
		default:
			if added := slices.Index(answered.added, listed[index].written); added >= 0 {
				answered.added[added] = repository.written
			} else {
				answered.replaced = append(answered.replaced, config.Replacement{From: listed[index].written, To: repository.written})
			}
			listed[index] = repository
		}
		if repository.directory == "" {
			fmt.Fprintf(out, "  %s, without a clone\n", repository.name)
		} else {
			fmt.Fprintf(out, "  %s is %s\n", repository.written, repository.name)
		}
	}
}

func cleanedAnswer(typed string) string {
	answer := strings.TrimSpace(typed)
	if last := len(answer) - 1; last > 0 && (answer[0] == '"' || answer[0] == '\'') && answer[last] == answer[0] {
		answer = answer[1:last]
	}
	// A terminal writes a dragged directory with its spaces escaped.
	answer = strings.ReplaceAll(answer, `\ `, " ")
	if len(answer) > 1 {
		answer = strings.TrimSuffix(answer, "/")
	}
	return answer
}

func (host *Host) readTypedRepository(answer string) (repository sharedRepository, rejection string) {
	parsed, err := config.RepositoryFromText(answer)
	switch {
	case answer == "." || answer == ".." || parsed.Directory != "" || err == nil && isCheckout(answer):
	case err == nil:
		return sharedRepository{written: answer, name: answer}, ""
	default:
		if name, ok := repositoryOfAddress(answer); ok {
			return sharedRepository{written: name, name: name}, ""
		}
		return sharedRepository{}, fmt.Sprintf("%q does not name a repository. Type owner/name, or a directory that starts with ~, /, ./, or ../", answer)
	}
	directory, err := directoryToList(answer)
	if err != nil {
		return sharedRepository{}, fmt.Sprintf("%s cannot be used: %v. Type the full path of a clone.", answer, err)
	}
	read, leftOut := host.readDirectory(config.RepositoryEntry{Directory: directory})
	if leftOut != nil {
		return sharedRepository{}, fmt.Sprintf("%s cannot be used: %s. %s", directory, leftOut.reason, leftOut.instead)
	}
	read.written = directory
	return read, ""
}

func isCheckout(directory string) bool {
	_, err := os.Stat(filepath.Join(directory, ".git"))
	return err == nil
}

func repositoryOfAddress(answer string) (string, bool) {
	// The address of a page inside a repository ends in two words that are not its owner and name.
	address := answer
	if host, _, _ := strings.Cut(answer, "/"); strings.Contains(host, ".") && !strings.ContainsAny(host, ":@") {
		address = "https://" + answer
	}
	page, err := url.Parse(address)
	if err != nil || !strings.HasPrefix(page.Scheme, "http") {
		return repositoryname.FromRemoteAddress(answer)
	}
	if strings.Count(strings.Trim(page.Path, "/"), "/") > 1 {
		return "", false
	}
	page.RawQuery, page.Fragment = "", ""
	return repositoryname.FromRemoteAddress(page.String())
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
