package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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

func tickRepositories(streams SetupStreams, choices []repositoryChoice) ([]string, error) {
	width := 0
	for _, choice := range choices {
		if choice.note() != "" {
			width = max(width, len(choice.written))
		}
	}
	options := make([]SetupOption, len(choices))
	var ticked []string
	for index, choice := range choices {
		label := choice.written
		if note := choice.note(); note != "" {
			label = fmt.Sprintf("%-*s   %s", width, choice.written, note)
		}
		options[index] = SetupOption{Value: choice.written, Label: label}
		if choice.inFile {
			ticked = append(ticked, choice.written)
		}
	}
	return streams.Questions.Tick("Which repositories should opr use?", options, ticked)
}

func (host *Host) repositoryChoices(entries []config.RepositoryEntry) []repositoryChoice {
	read, leftOut := host.readEntries(entries)
	var choices []repositoryChoice
	listedNames, listedDirectories, listedTexts := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var parents []string
	for index, entry := range entries {
		choice := repositoryChoice{sharedRepository: read[index], inFile: true}
		if leftOut[index] != nil {
			choice.written, choice.leftOut = entry.Written(), leftOut[index].reason
		}
		if entry.Directory != "" {
			if directory, err := host.ResolvePath(entry.Directory); err == nil {
				choice.directory = filepath.Clean(directory)
				listedDirectories[choice.directory] = true
				parents = append(parents, filepath.Dir(choice.directory))
			}
		}
		listedNames[strings.ToLower(choice.name)] = true
		if !listedTexts[choice.written] {
			listedTexts[choice.written] = true
			choices = append(choices, choice)
		}
	}
	if len(parents) == 0 {
		parents = usualCloneParents()
	}

	for _, neighbor := range host.readClonesIn(parents) {
		name := strings.ToLower(neighbor.name)
		if listedNames[name] || listedDirectories[filepath.Clean(neighbor.directory)] {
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

func (host *Host) readClonesIn(parents []string) []sharedRepository {
	var directories []string
	for _, parent := range parents {
		for _, clone := range mainClonesWithinTimeLimit(parent) {
			if directory, err := directoryToList(clone); err == nil {
				directories = append(directories, directory)
			}
		}
	}
	slices.Sort(directories)
	directories = slices.Compact(directories)

	read := make([]sharedRepository, len(directories))
	leftOut := make([]*leftOutDirectory, len(directories))
	slots := make(chan struct{}, clonesReadAtOnce)
	var group sync.WaitGroup
	for index, directory := range directories {
		slots <- struct{}{}
		group.Go(func() {
			defer func() { <-slots }()
			read[index], leftOut[index] = host.readDirectory(config.RepositoryEntry{Directory: directory})
		})
	}
	group.Wait()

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
