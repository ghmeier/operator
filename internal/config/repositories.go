package config

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

var repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

var directoryPrefixes = []string{"~", "/", "./", "../"}

type RepositoryEntry struct {
	Name      string
	Directory string
	Remote    string
}

func (entry RepositoryEntry) Written() string {
	return cmp.Or(entry.Name, entry.Directory)
}

func repositoriesFrom(value any) ([]RepositoryEntry, error) {
	var listed []any
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case []any:
		listed = typed
	case []map[string]any:
		for _, table := range typed {
			listed = append(listed, table)
		}
	default:
		return nil, errors.New(`repositories must be a list, such as ["~/git/your-repository", "your-organization/your-repository"]`)
	}
	entries := make([]RepositoryEntry, len(listed))
	for index, element := range listed {
		var err error
		if entries[index], err = repositoryFrom(index+1, element); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

func repositoryFrom(position int, element any) (RepositoryEntry, error) {
	switch typed := element.(type) {
	case string:
		return RepositoryFromText(typed)
	case map[string]any:
		return repositoryFromTable(position, typed)
	}
	return RepositoryEntry{}, fmt.Errorf("repositories entry %d (%v) must be a directory, \"owner/name\", or a table with path and remote", position, element)
}

func RepositoryFromText(text string) (RepositoryEntry, error) {
	if slices.ContainsFunc(directoryPrefixes, func(prefix string) bool { return strings.HasPrefix(text, prefix) }) {
		return RepositoryEntry{Directory: text}, nil
	}
	if !repositoryPattern.MatchString(text) {
		return RepositoryEntry{}, fmt.Errorf(`repositories entry %q must be written as "owner/name", or be a directory that starts with ~, /, ./, or ../`, text)
	}
	return RepositoryEntry{Name: text}, nil
}

func repositoryFromTable(position int, table map[string]any) (RepositoryEntry, error) {
	var entry RepositoryEntry
	for _, key := range slices.Sorted(maps.Keys(table)) {
		text, isText := table[key].(string)
		var target *string
		switch key {
		case "path":
			target = &entry.Directory
		case "remote":
			target = &entry.Remote
		default:
			return RepositoryEntry{}, fmt.Errorf("repositories entry %d has the unknown key %q; a table takes path and remote", position, key)
		}
		if !isText || text == "" {
			return RepositoryEntry{}, fmt.Errorf("repositories entry %d: %s must be text that is not empty", position, key)
		}
		*target = text
	}
	if entry.Directory == "" {
		return RepositoryEntry{}, fmt.Errorf("repositories entry %d needs path, the directory of a clone", position)
	}
	return entry, nil
}
