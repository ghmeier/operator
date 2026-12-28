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
	"strings"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/repositoryname"
)

type SetupOption = struct{ Value, Label string }

type SetupQuestions interface {
	Tick(question string, options []SetupOption, ticked []string) ([]string, error)
	Type(question string, check func(answer string) error) (string, error)
	Confirm(question string, yesIsDefault bool) (bool, error)
}

var ErrSetupInterrupted = errors.New("setup was interrupted")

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

func askSetupQuestions(streams SetupStreams, opened openedConfiguration, available []Plugin) (ends, problems bool, err error) {
	out := streams.Output
	note := ""
	if opened.isNew {
		note = " (not written yet)"
	}
	writeConfigurationPath(out, opened.path, note)

	wanted, offered, err := askPlugins(streams, available, opened.file.Plugins)
	if err != nil {
		return false, false, err
	}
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
		answered, err := askRepositories(streams, opened.file)
		if err != nil {
			return false, false, err
		}
		changes.Repositories, changes.Replacements, changes.RemovedRepositories = answered.added, answered.replaced, answered.removed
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
	if changes.Plugins == nil && len(changes.Repositories) == 0 && len(changes.Replacements) == 0 && len(changes.RemovedRepositories) == 0 && changes.MCPAddress == "" {
		if offered || readsRepositories {
			fmt.Fprintln(out)
		}
		return false, false, nil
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
	if len(changes.RemovedRepositories) > 0 {
		fmt.Fprintln(out, "Remove repositories: "+strings.Join(changes.RemovedRepositories, ", "))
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

func writeConfiguration(streams SetupStreams, opened openedConfiguration, changes config.Changes) (ends, problems bool, err error) {
	out := streams.Output
	edited, err := config.Edit(opened.text, changes)
	if err != nil {
		if opened.isNew {
			writeFindings(out, problemFindings(err))
			return true, true, nil
		}
		writeByHand(out, fmt.Sprintf("Could not edit %s safely (%v).", opened.path, err), changes)
		return false, false, nil
	}
	written := opened.path
	if !opened.isNew {
		if resolved, err := filepath.EvalSymlinks(opened.path); err == nil {
			written = resolved
		}
		if err := unwritable(written); err != nil {
			writeByHand(out, fmt.Sprintf("%s cannot be written: %v.", written, err), changes)
			return false, false, nil
		}
	}
	accepted, err := streams.Questions.Confirm(fmt.Sprintf("Write this to %s?", opened.path), true)
	if err != nil {
		return false, false, err
	}
	if !accepted {
		fmt.Fprintln(out, "Nothing was written.")
		if !opened.isNew {
			fmt.Fprintln(out)
		}
		return opened.isNew, false, nil
	}

	if opened.isNew {
		err = config.Create(opened.path, edited)
	} else {
		err = overwriteUnchanged(opened.path, opened.text, edited)
	}
	switch {
	case errors.Is(err, config.ErrAlreadyExists) || errors.Is(err, errChangedMeanwhile):
		fmt.Fprintf(out, "%s changed while setup was asking, so nothing was written. Run opr --setup again.\n", opened.path)
		return true, true, nil
	case err != nil:
		// The path in the error is that of a temporary file.
		var pathError *fs.PathError
		if errors.As(err, &pathError) {
			err = pathError.Err
		}
		writeByHand(out, fmt.Sprintf("%s could not be written: %v.", written, err), changes)
		return true, true, nil
	}
	fmt.Fprintln(out)
	return false, false, nil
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

func askPlugins(streams SetupStreams, available []Plugin, listed []string) (wanted []string, offered bool, err error) {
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

	var chosen []string
	if len(names) > 0 {
		options := make([]SetupOption, len(names))
		var ticked []string
		for index, name := range names {
			options[index] = SetupOption{Value: name, Label: fmt.Sprintf("%-*s   %s", width, name, adds[index])}
			if slices.Contains(listed, name) {
				ticked = append(ticked, name)
			}
		}
		if chosen, err = streams.Questions.Tick("What should opr show?", options, ticked); err != nil {
			return nil, false, err
		}
	}

	wanted = []string{}
	for _, name := range listed {
		if slices.Contains(chosen, name) || !slices.Contains(names, name) {
			wanted = append(wanted, name)
		}
	}
	for _, name := range names {
		if slices.Contains(chosen, name) && !slices.Contains(listed, name) {
			wanted = append(wanted, name)
		}
	}
	return wanted, len(names) > 0, nil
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
	removed  []string
	any      bool
}

func askRepositories(streams SetupStreams, file *config.File) (answeredRepositories, error) {
	out := streams.Output
	entries := slices.DeleteFunc(slices.Clone(file.Repositories), isPlaceholder)
	host := &Host{file: file}
	choices := host.repositoryChoices(entries)
	answered := answeredRepositories{}
	var listed []sharedRepository
	var setAside []repositoryChoice

	fmt.Fprintln(out)
	question, yesIsDefault := "Add a repository?", true
	if len(choices) > 0 {
		question, yesIsDefault = "Add another repository?", false
		ticked, err := tickRepositories(streams, choices)
		if err != nil {
			return answered, err
		}
		for _, choice := range choices {
			switch {
			case !slices.Contains(ticked, choice.written):
				setAside = append(setAside, choice)
				if choice.inFile {
					answered.removed = append(answered.removed, choice.written)
				}
			default:
				listed = append(listed, choice.sharedRepository)
				if !choice.inFile {
					answered.added = append(answered.added, choice.written)
				}
			}
		}
	}

	for {
		adding, err := streams.Questions.Confirm(question, yesIsDefault)
		if err != nil {
			return answered, err
		}
		if !adding {
			break
		}
		var repository sharedRepository
		var index int
		typed, err := streams.Questions.Type("Add a repository: the directory of a clone, or owner/name (enter to go on)", func(typed string) (err error) {
			if strings.TrimSpace(typed) == "" {
				return nil
			}
			repository, index, err = host.readRepositoryToAdd(typed, listed)
			return err
		})
		if err != nil {
			return answered, err
		}
		if strings.TrimSpace(typed) == "" {
			break
		}
		if index < 0 {
			repository = answered.include(repository, setAside)
			listed = append(listed, repository)
		} else {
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
		question, yesIsDefault = "Add another repository?", false
	}
	answered.any = len(listed) > 0
	return answered, nil
}

func (answered *answeredRepositories) include(typed sharedRepository, setAside []repositoryChoice) sharedRepository {
	sameName := func(choice repositoryChoice) bool { return strings.EqualFold(choice.name, typed.name) }
	keep := func(written string) {
		answered.removed = slices.DeleteFunc(answered.removed, func(removed string) bool { return removed == written })
	}
	same := slices.IndexFunc(setAside, func(choice repositoryChoice) bool {
		return sameName(choice) && (typed.directory == "" || choice.directory != "" && filepath.Clean(choice.directory) == filepath.Clean(typed.directory))
	})
	if same >= 0 {
		choice := setAside[same]
		if choice.inFile {
			keep(choice.written)
		} else {
			answered.added = append(answered.added, choice.written)
		}
		return choice.sharedRepository
	}
	named := slices.IndexFunc(setAside, func(choice repositoryChoice) bool { return sameName(choice) && choice.directory == "" })
	if named >= 0 {
		keep(setAside[named].written)
		answered.replaced = append(answered.replaced, config.Replacement{From: setAside[named].written, To: typed.written})
		return typed
	}
	answered.added = append(answered.added, typed.written)
	return typed
}

func (host *Host) readRepositoryToAdd(typed string, listed []sharedRepository) (repository sharedRepository, replaces int, err error) {
	repository, rejection := host.readTypedRepository(cleanedAnswer(typed))
	if rejection != "" {
		return repository, -1, errors.New(rejection)
	}
	replaces = slices.IndexFunc(listed, func(other sharedRepository) bool { return strings.EqualFold(other.name, repository.name) })
	if replaces >= 0 && (repository.directory == "" || listed[replaces].directory != "") {
		return repository, replaces, fmt.Errorf("%s is listed already", repository.name)
	}
	return repository, replaces, nil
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
