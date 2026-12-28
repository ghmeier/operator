package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ghmeier/operator/internal/config"
)

const clonesReadAtOnce = 8

// macOS asks for permission when a program looks inside one of these folders of the home directory.
var guardedHomeFolders = []string{"Desktop", "Documents", "Downloads"}

type repositoryChoice struct {
	sharedRepository
	inFile  bool
	leftOut string
}

func (choice repositoryChoice) note() string {
	switch {
	case choice.leftOut != "":
		return choice.leftOut
	case choice.directory != "":
		return choice.name
	}
	return ""
}

func columnLabel(value, note string, width int) string {
	if note == "" {
		return value
	}
	return fmt.Sprintf("%-*s   %s", width, value, note)
}

func describeEntry(entry config.RepositoryEntry) string {
	if entry.Remote == "" {
		return entry.Written()
	}
	return fmt.Sprintf("%s (remote %s)", entry.Written(), entry.Remote)
}

func choiceValue(entry config.RepositoryEntry) string {
	if entry.Remote == "" {
		return entry.Written()
	}
	return fmt.Sprintf("{ path = %q, remote = %q }", entry.Directory, entry.Remote)
}

func tickRepositories(streams SetupStreams, choices []repositoryChoice) ([]sharedRepository, error) {
	width := 0
	for _, choice := range choices {
		if choice.note() != "" {
			width = max(width, len(describeEntry(choice.entry)))
		}
	}
	options := make([]SetupOption, len(choices))
	var tickedBefore []string
	for index, choice := range choices {
		options[index] = SetupOption{Value: choiceValue(choice.entry), Label: columnLabel(describeEntry(choice.entry), choice.note(), width)}
		if choice.inFile {
			tickedBefore = append(tickedBefore, options[index].Value)
		}
	}
	values, err := streams.Questions.Tick("Which repositories should opr use?", options, tickedBefore)
	var ticked []sharedRepository
	for index, choice := range choices {
		if slices.Contains(values, options[index].Value) {
			ticked = append(ticked, choice.sharedRepository)
		}
	}
	return ticked, err
}

func (host *Host) repositoryChoices(entries []config.RepositoryEntry) []repositoryChoice {
	read, leftOut := host.readEntries(entries, len(entries))
	var choices []repositoryChoice
	listedNames, listedDirectories := map[string]bool{}, map[string]bool{}
	var parents []string
	for index, entry := range entries {
		choice := repositoryChoice{sharedRepository: read[index], inFile: true}
		choice.entry = entry
		if leftOut[index] != nil {
			choice.leftOut = leftOut[index].reason
		}
		if entry.Directory != "" {
			if directory, err := host.ResolvePath(entry.Directory); err == nil {
				choice.directory = filepath.Clean(directory)
				listedDirectories[choice.directory] = true
				parents = append(parents, filepath.Dir(choice.directory))
			}
		}
		listedNames[strings.ToLower(choice.name)] = true
		if !slices.ContainsFunc(choices, func(other repositoryChoice) bool { return other.entry == entry }) {
			choices = append(choices, choice)
		}
	}
	if len(parents) == 0 {
		parents = usualCloneParents()
	}

	slices.Sort(parents)
	for _, neighbor := range host.readClonesIn(slices.Compact(parents), listedDirectories) {
		name := strings.ToLower(neighbor.name)
		if listedNames[name] {
			continue
		}
		listedNames[name] = true
		choices = append(choices, repositoryChoice{sharedRepository: neighbor})
	}
	return choices
}

func usualCloneParents() []string {
	var parents []string
	if root, err := config.ExpandHome(DefaultCloneRoot); err == nil {
		parents = append(parents, root)
	}
	directory, err := os.Getwd()
	if err != nil {
		return parents
	}
	for ; directory != filepath.Dir(directory); directory = filepath.Dir(directory) {
		if isCheckout(directory) {
			return append(parents, filepath.Dir(directory))
		}
	}
	return parents
}

func (host *Host) readClonesIn(parents []string, listedDirectories map[string]bool) []sharedRepository {
	var directories []string
	for _, parent := range parents {
		for _, clone := range mainClonesWithinTimeLimit(parent) {
			if directory, err := directoryToList(clone); err == nil && !listedDirectories[clone] {
				directories = append(directories, directory)
			}
		}
	}
	slices.Sort(directories)
	entries := make([]config.RepositoryEntry, len(directories))
	for index, directory := range directories {
		entries[index] = config.RepositoryEntry{Directory: directory}
	}

	read, leftOut := host.readEntries(entries, clonesReadAtOnce)
	var usable []sharedRepository
	for index, repository := range read {
		if leftOut[index] == nil {
			usable = append(usable, repository)
		}
	}
	return usable
}

func mainClonesWithinTimeLimit(parent string) []string {
	found := make(chan []string, 1)
	go func() { found <- mainClones(parent) }()
	// A directory on a mount that stopped answering blocks even listing it.
	select {
	case clones := <-found:
		return clones
	case <-time.After(remoteTimeLimit):
		return nil
	}
}

func mainClones(parent string) []string {
	home, _ := os.UserHomeDir()
	children, _ := os.ReadDir(parent)
	var clones []string
	for _, child := range children {
		if strings.HasPrefix(child.Name(), ".") || parent == home && slices.Contains(guardedHomeFolders, child.Name()) {
			continue
		}
		directory := filepath.Join(parent, child.Name())
		// A linked worktree has a .git file where a main clone has a directory.
		if info, err := os.Stat(filepath.Join(directory, ".git")); err == nil && info.IsDir() {
			clones = append(clones, directory)
		}
	}
	return clones
}
