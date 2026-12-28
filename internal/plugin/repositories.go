package plugin

import (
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

var (
	remoteTimeLimit = 5 * time.Second
	statDirectory   = os.Stat
)

var preferredRemotes = []string{"upstream", "origin"}

type Checkouts map[string]string

func (checkouts Checkouts) Listed(repository string) string {
	return checkouts[strings.ToLower(repository)]
}

func (checkouts Checkouts) Directory(repository, cloneRoot string) string {
	if listed := checkouts.Listed(repository); listed != "" {
		return listed
	}
	assumed := filepath.Join(cloneRoot, path.Base(repository))
	found, err := os.Stat(assumed)
	if err != nil {
		return assumed
	}
	for _, listed := range checkouts {
		if other, err := os.Stat(listed); err == nil && os.SameFile(found, other) {
			return ""
		}
	}
	return assumed
}

type sharedRepository struct {
	written   string
	name      string
	directory string
	remote    string
	entry     config.RepositoryEntry
}

type leftOutDirectory struct {
	directory string
	reason    string
	fix       string
	instead   string
}

type noRepositoriesError struct{ error }

func (missing noRepositoriesError) Unwrap() error { return missing.error }

// NoRepositories marks an error that only says a list of repositories is empty.
func NoRepositories(err error) error {
	return noRepositoriesError{err}
}

func NoClone(repository string) error {
	return fmt.Errorf("%s has no clone; list its directory in repositories", repository)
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

func (host *Host) readEntries(entries []config.RepositoryEntry, atOnce int) ([]sharedRepository, []*leftOutDirectory) {
	read := make([]sharedRepository, len(entries))
	leftOut := make([]*leftOutDirectory, len(entries))
	slots := make(chan struct{}, atOnce)
	var group sync.WaitGroup
	for index, entry := range entries {
		if entry.Directory == "" {
			read[index] = sharedRepository{written: entry.Name, name: entry.Name, entry: entry}
			continue
		}
		slots <- struct{}{}
		group.Go(func() {
			defer func() { <-slots }()
			read[index], leftOut[index] = host.readDirectory(entry)
		})
	}
	group.Wait()
	return read, leftOut
}

func (host *Host) readRepositories(entries []config.RepositoryEntry) []error {
	read, leftOut := host.readEntries(entries, len(entries))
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
	return failures
}

func (host *Host) withUnusableRepositories(failures []error) []error {
	reasons := []error{errors.New("repositories has no entry that can be used")}
	for _, directory := range host.leftOut {
		reasons = append(reasons, fmt.Errorf("%s %s", directory.describe(), directory.fix))
	}
	for _, failure := range failures {
		var missing noRepositoriesError
		if !errors.As(failure, &missing) {
			reasons = append(reasons, failure)
		}
	}
	return reasons
}

func (directory leftOutDirectory) describe() string {
	return fmt.Sprintf("repositories: %s is left out: %s.", directory.directory, directory.reason)
}

func (host *Host) readDirectory(entry config.RepositoryEntry) (sharedRepository, *leftOutDirectory) {
	directory, err := host.ResolvePath(entry.Directory)
	if err != nil {
		return sharedRepository{}, &leftOutDirectory{directory: entry.Directory, reason: err.Error(), fix: "Write the full path of a clone.", instead: "Type the full path of a clone."}
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteTimeLimit)
	defer cancel()
	type inspection struct {
		repository sharedRepository
		leftOut    *leftOutDirectory
	}
	inspected := make(chan inspection, 1)
	go func() {
		repository, leftOut := inspectDirectory(ctx, directory, entry)
		inspected <- inspection{repository, leftOut}
	}()
	// A directory on a mount that stopped answering blocks even os.Stat, which no context can stop.
	select {
	case found := <-inspected:
		if ctx.Err() == nil {
			return found.repository, found.leftOut
		}
	case <-ctx.Done():
	}
	return sharedRepository{}, &leftOutDirectory{directory: directory, reason: fmt.Sprintf("it did not answer within %s", remoteTimeLimit), fix: "Check that its disk or network mount answers, or take it out of the list.", instead: "Check that its disk or network mount answers, or type owner/name."}
}

func inspectDirectory(ctx context.Context, directory string, entry config.RepositoryEntry) (sharedRepository, *leftOutDirectory) {
	leftOut := func(reason, fix, instead string) (sharedRepository, *leftOutDirectory) {
		return sharedRepository{}, &leftOutDirectory{directory: directory, reason: reason, fix: fix, instead: instead}
	}
	switch info, err := statDirectory(directory); {
	case errors.Is(err, fs.ErrNotExist):
		return leftOut("there is no such directory", "Clone there, or take it out of the list.", "Type the directory of a clone, or owner/name.")
	case err != nil:
		return leftOut(err.Error(), "Make it readable, or take it out of the list.", "Type a directory that can be read, or owner/name.")
	case !info.IsDir():
		return leftOut("it is not a directory", "List the directory of a clone, or take it out of the list.", "Type the directory of a clone, or owner/name.")
	}
	// git answers for a directory inside a checkout as it does for the checkout itself.
	if _, err := os.Stat(filepath.Join(directory, ".git")); err != nil {
		return leftOut("it is not a git checkout", "List the root directory of a clone, or take it out of the list.", "Type the root directory of a clone, or owner/name.")
	}

	git := func(arguments ...string) (string, error) {
		output, err := shell.RunInWithInputContext(ctx, directory, "", append([]string{"git", "remote"}, arguments...)...)
		return strings.TrimSpace(string(output)), err
	}
	// git's own message can quote a remote's address, which can hold a token, so it is not passed on.
	cannotRead := func() (sharedRepository, *leftOutDirectory) {
		return leftOut("git cannot read its remotes", "Run `git remote -v` there to see why.", "Run `git remote -v` there to see why, or type owner/name.")
	}
	listed, err := git()
	if err != nil {
		return cannotRead()
	}
	// git can use an address as a remote's name, and an address can hold a token.
	remotes := slices.DeleteFunc(strings.Fields(listed), func(name string) bool { return strings.ContainsAny(name, ":@") })
	wanted := preferredRemotes
	if entry.Remote != "" {
		wanted = []string{entry.Remote}
	}
	chosen := slices.IndexFunc(wanted, func(name string) bool { return slices.Contains(remotes, name) })
	if chosen < 0 {
		fix := "Add one with `git remote add origin <address>`, or take it out of the list."
		instead := "Add one with `git remote add origin <address>` and type the directory again, or type owner/name."
		if len(remotes) > 0 {
			table := fmt.Sprintf("{ path = %q, remote = %q }", entry.Directory, remotes[0])
			fix = fmt.Sprintf("Set remote to one of its remotes (%s), as in %s.", strings.Join(remotes, ", "), table)
			instead = fmt.Sprintf("To use one of its remotes (%s), add this line to repositories in the file: %s,", strings.Join(remotes, ", "), table)
		}
		if entry.Remote != "" {
			return leftOut(fmt.Sprintf("it has no remote named %q", entry.Remote), fix, instead)
		}
		return leftOut("it has no upstream or origin remote", fix, instead)
	}
	remote := wanted[chosen]
	address, err := git("get-url", remote)
	if err != nil {
		return cannotRead()
	}
	name, readable := repositoryname.FromRemoteAddress(address)
	if !readable {
		return leftOut(fmt.Sprintf("the address of the %s remote does not end in an owner and a name", remote), "Set remote to another remote, or list the repository as \"owner/name\".", "Type owner/name instead.")
	}
	return sharedRepository{written: entry.Directory, name: name, directory: directory, remote: remote, entry: entry}, nil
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
