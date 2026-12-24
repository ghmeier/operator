package plugin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/repositoryname"
	"github.com/ghmeier/operator/internal/shell"
)

const DefaultCloneRoot = "~/git"

const remoteTimeLimit = 5 * time.Second

var preferredRemotes = []string{"upstream", "origin"}

type Checkouts map[string]string

func (checkouts Checkouts) Listed(repository string) string {
	return checkouts[strings.ToLower(repository)]
}

func (checkouts Checkouts) Directory(repository, cloneRoot string) string {
	return cmp.Or(checkouts.Listed(repository), filepath.Join(cloneRoot, path.Base(repository)))
}

type sharedRepository struct {
	written   string
	name      string
	directory string
	remote    string
}

type leftOutDirectory struct {
	directory string
	reason    string
	fix       string
}

func (host *Host) Repositories() []string {
	var names []string
	for _, repository := range host.repositories {
		names = append(names, repository.name)
	}
	return names
}

func (host *Host) Checkouts() Checkouts {
	checkouts := Checkouts{}
	for _, repository := range host.repositories {
		if repository.directory != "" {
			checkouts[strings.ToLower(repository.name)] = repository.directory
		}
	}
	return checkouts
}

func (host *Host) readRepositories(entries []config.RepositoryEntry) []error {
	read := make([]sharedRepository, len(entries))
	leftOut := make([]*leftOutDirectory, len(entries))
	var group sync.WaitGroup
	for index, entry := range entries {
		if entry.Directory == "" {
			read[index] = sharedRepository{written: entry.Name, name: entry.Name}
			continue
		}
		group.Go(func() {
			read[index], leftOut[index] = host.readDirectory(entry)
		})
	}
	group.Wait()

	var failures []error
	for index, repository := range read {
		if leftOut[index] != nil {
			host.leftOut = append(host.leftOut, *leftOut[index])
			continue
		}
		earlier := slices.IndexFunc(host.repositories, func(listed sharedRepository) bool { return strings.EqualFold(listed.name, repository.name) })
		if earlier >= 0 {
			failures = append(failures, fmt.Errorf("repositories entries %q and %q are both %s; keep one of them", host.repositories[earlier].written, repository.written, repository.name))
			continue
		}
		host.repositories = append(host.repositories, repository)
	}
	if len(entries) > 0 && len(host.repositories) == 0 {
		failures = append(failures, errors.New("repositories has no entry that can be used"))
		for _, directory := range host.leftOut {
			failures = append(failures, fmt.Errorf("%s %s", directory.describe(), directory.fix))
		}
	}
	return failures
}

func (directory leftOutDirectory) describe() string {
	return fmt.Sprintf("repositories: %s is left out: %s.", directory.directory, directory.reason)
}

func (host *Host) readDirectory(entry config.RepositoryEntry) (sharedRepository, *leftOutDirectory) {
	directory, err := host.ResolvePath(entry.Directory)
	if err != nil {
		return sharedRepository{}, &leftOutDirectory{directory: entry.Directory, reason: err.Error(), fix: "Write the full path of a clone."}
	}
	leftOut := func(reason, fix string) (sharedRepository, *leftOutDirectory) {
		return sharedRepository{}, &leftOutDirectory{directory: directory, reason: reason, fix: fix}
	}
	switch info, err := os.Stat(directory); {
	case errors.Is(err, fs.ErrNotExist):
		return leftOut("there is no such directory", "Clone there, or take it out of the list.")
	case err != nil:
		return leftOut(err.Error(), "Make it readable, or take it out of the list.")
	case !info.IsDir():
		return leftOut("it is not a directory", "List the directory of a clone, or take it out of the list.")
	}
	// git answers for a directory inside a checkout as it does for the checkout itself.
	if _, err := os.Stat(filepath.Join(directory, ".git")); err != nil {
		return leftOut("it is not a git checkout", "List the root directory of a clone, or take it out of the list.")
	}

	ctx, cancel := context.WithTimeout(context.Background(), remoteTimeLimit)
	defer cancel()
	git := func(arguments ...string) (string, error) {
		output, err := shell.RunInWithInputContext(ctx, directory, "", append([]string{"git", "remote"}, arguments...)...)
		return strings.TrimSpace(string(output)), err
	}
	// git's own message can quote a remote's address, which can hold a token, so it is not passed on.
	cannotRead := func() (sharedRepository, *leftOutDirectory) {
		return leftOut("git cannot read its remotes", "Run `git remote -v` there to see why.")
	}
	listed, err := git()
	if err != nil {
		return cannotRead()
	}
	remotes := strings.Fields(listed)
	wanted := preferredRemotes
	if entry.Remote != "" {
		wanted = []string{entry.Remote}
	}
	chosen := slices.IndexFunc(wanted, func(name string) bool { return slices.Contains(remotes, name) })
	if chosen < 0 {
		fix := "Add one with `git remote add origin <address>`, or take it out of the list."
		if len(remotes) > 0 {
			fix = fmt.Sprintf("Set remote to one of its remotes (%s), as in { path = %q, remote = %q }.", strings.Join(remotes, ", "), entry.Directory, remotes[0])
		}
		if entry.Remote != "" {
			return leftOut(fmt.Sprintf("it has no remote named %q", entry.Remote), fix)
		}
		return leftOut("it has no upstream or origin remote", fix)
	}
	remote := wanted[chosen]
	address, err := git("get-url", remote)
	if err != nil {
		return cannotRead()
	}
	name, readable := repositoryname.FromRemoteAddress(address)
	if !readable {
		return leftOut(fmt.Sprintf("the address of the %s remote does not end in an owner and a name", remote), "Set remote to another remote, or list the repository as \"owner/name\".")
	}
	return sharedRepository{written: entry.Directory, name: name, directory: directory, remote: remote}, nil
}

func (host *Host) directoriesCheck() (Check, bool) {
	var read []string
	for _, repository := range host.repositories {
		if repository.directory != "" {
			read = append(read, fmt.Sprintf("%s is %s (%s)", repository.directory, repository.name, repository.remote))
		}
	}
	if len(read) == 0 && len(host.leftOut) == 0 {
		return Check{}, false
	}
	return Check{Title: "repositories", Run: func() []Finding {
		var findings []Finding
		if len(read) > 0 {
			findings = append(findings, Finding{Severity: Passed, Text: "repositories: " + strings.Join(read, ", ") + "."})
		}
		for _, directory := range host.leftOut {
			findings = append(findings, Finding{Severity: Warning, Text: directory.describe(), Fix: directory.fix})
		}
		return findings
	}}, true
}
