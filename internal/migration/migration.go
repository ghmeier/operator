package migration

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/plugin"
)

const (
	oldName               = "prs"
	newName               = "opr"
	oldPluginName         = "watcher"
	newPluginName         = "operator"
	oldTodosKind          = "watcher-todos"
	newTodosKind          = "operator-todos"
	backupSuffix          = ".before-opr"
	configurationFileName = "config.toml"
)

var oldReferencedNames = []string{
	oldPluginName, "watcher_chat", "watcher_turn", "watcher_failed", "watcher_paused",
	"watcher_todo", "watcher_todo_resolved", "watcher_todo_done",
}

var (
	oldTableHeader = regexp.MustCompile(`^(\s*\[\[?\s*)` + oldPluginName + `(\s*[\].])`)
	oldKey         = regexp.MustCompile(`^(\s*)` + oldPluginName + `(\s*[=.])`)
	oldQuotedName  = regexp.MustCompile(`"(` + strings.Join(oldReferencedNames, "|") + `)"|'(` + strings.Join(oldReferencedNames, "|") + `)'`)
)

func MoveFromPrs(configurationPath string, out io.Writer) error {
	oldConfigurationDirectory, newConfigurationDirectory, err := directoryPair("XDG_CONFIG_HOME", ".config")
	if err != nil {
		return err
	}
	oldStateDirectory, newStateDirectory, err := directoryPair("XDG_STATE_HOME", filepath.Join(".local", "state"))
	if err != nil {
		return err
	}
	if err := refuseConfigurationInsideOldDirectory(configurationPath, oldConfigurationDirectory, newConfigurationDirectory); err != nil {
		return err
	}
	// State files are named after a hash of the configuration file's path, which moving the directory changed.
	oldStateSuffix := plugin.StateFileName("", filepath.Join(oldConfigurationDirectory, configurationFileName))
	newStateSuffix := plugin.StateFileName("", filepath.Join(newConfigurationDirectory, configurationFileName))

	steps := []func() (string, error){
		func() (string, error) {
			return moveDirectoryStep("configuration", oldConfigurationDirectory, newConfigurationDirectory)
		},
		func() (string, error) {
			return moveDirectoryStep("state", oldStateDirectory, newStateDirectory)
		},
		func() (string, error) {
			return renameStateFilesStep(newStateDirectory, oldStateSuffix, newStateSuffix)
		},
		func() (string, error) { return rewriteConfigurationStep(configurationPath) },
	}
	var changes []string
	for _, step := range steps {
		change, err := step()
		if err != nil {
			return err
		}
		if change != "" {
			changes = append(changes, change)
		}
	}
	environmentLine := legacyEnvironmentLine()
	if len(changes) == 0 {
		if environmentLine == "" {
			return nil
		}
		_, err = fmt.Fprintln(out, environmentLine)
		return err
	}
	if environmentLine != "" {
		changes = append(changes, "  "+environmentLine)
	}
	lines := append([]string{fmt.Sprintf("Moved your %s setup to %s:", oldName, newName)}, changes...)
	lines = append(lines, fmt.Sprintf("Quit any %s that is still running; it no longer shares this setup.", oldName))
	lines = append(lines, toolServerRegistrationLines(configurationPath)...)
	_, err = fmt.Fprintln(out, strings.Join(lines, "\n"))
	return err
}

func moveDirectoryStep(label, from, to string) (string, error) {
	moved, err := moveDirectory(from, to)
	if err != nil || !moved {
		return "", err
	}
	return fmt.Sprintf("  %s: %s -> %s", label, from, to), nil
}

func renameStateFilesStep(directory, oldSuffix, newSuffix string) (string, error) {
	renamed, err := renameStateFiles(directory, oldSuffix, newSuffix)
	if err != nil || renamed == 0 {
		return "", err
	}
	return fmt.Sprintf("  state files: %d renamed in %s to follow the configuration file", renamed, directory), nil
}

func rewriteConfigurationStep(configurationPath string) (string, error) {
	backupPath, err := rewriteConfiguration(configurationPath)
	if err != nil || backupPath == "" {
		return "", err
	}
	return fmt.Sprintf("  %s: [%s] is now [%s], and %q names now read %q; the original is at %s",
		configurationPath, oldPluginName, newPluginName, oldPluginName, newPluginName, backupPath), nil
}

func legacyEnvironmentLine() string {
	if os.Getenv("PRS_CONFIG") != "" && os.Getenv("OPR_CONFIG") == "" {
		return "PRS_CONFIG is no longer read; set OPR_CONFIG instead"
	}
	return ""
}

func toolServerRegistrationLines(configurationPath string) []string {
	file, err := config.Load(configurationPath)
	if err != nil || file.MCP.Address == "" {
		return nil
	}
	return []string{
		"Register the new tool server with Claude Code:",
		fmt.Sprintf("  claude mcp remove %s --scope user", oldName),
		fmt.Sprintf("  claude mcp add --transport http --scope user %s http://%s/mcp", newName, file.MCP.Address),
	}
}

func directoryPair(environmentVariable, homeRelative string) (string, string, error) {
	base := os.Getenv(environmentVariable)
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", err
		}
		base = filepath.Join(home, homeRelative)
	}
	return filepath.Join(base, oldName), filepath.Join(base, newName), nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func refuseConfigurationInsideOldDirectory(configurationPath, oldDirectory, newDirectory string) error {
	if !exists(oldDirectory) {
		return nil
	}
	absolute, err := filepath.Abs(configurationPath)
	if err != nil {
		return nil
	}
	relative, err := filepath.Rel(oldDirectory, absolute)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return nil
	}
	return fmt.Errorf("%s is inside %s, which %s moves to %s; point OPR_CONFIG or --config at %s and run %s again",
		configurationPath, oldDirectory, newName, newDirectory, filepath.Join(newDirectory, configurationFileName), newName)
}

func moveDirectory(from, to string) (bool, error) {
	if !exists(from) {
		return false, nil
	}
	if exists(to) {
		return mergeDirectory(from, to)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return false, moveError(from, to, err)
	}
	if err := os.Rename(from, to); err != nil {
		return false, moveError(from, to, err)
	}
	return true, nil
}

func mergeDirectory(from, to string) (bool, error) {
	incoming, err := os.ReadDir(from)
	if err != nil {
		return false, moveError(from, to, err)
	}
	existing, err := os.ReadDir(to)
	if err != nil {
		return false, moveError(from, to, err)
	}
	var collisions []string
	for _, entry := range incoming {
		if slices.ContainsFunc(existing, func(other os.DirEntry) bool { return other.Name() == entry.Name() }) {
			collisions = append(collisions, entry.Name())
		}
	}
	if len(collisions) > 0 {
		return false, fmt.Errorf("both %s and %s exist and both have %s; merge them by hand, then run %s again",
			from, to, strings.Join(collisions, ", "), newName)
	}
	for _, entry := range incoming {
		if err := os.Rename(filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())); err != nil {
			return false, moveError(filepath.Join(from, entry.Name()), to, err)
		}
	}
	if err := os.Remove(from); err != nil {
		return false, moveError(from, to, err)
	}
	return true, nil
}

func moveError(from, to string, err error) error {
	return fmt.Errorf("could not move %s to %s: %w; move it by hand, then run %s again", from, to, err, newName)
}

func renameStateFiles(directory, oldSuffix, newSuffix string) (int, error) {
	entries, err := os.ReadDir(directory)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	renamed := 0
	for _, entry := range entries {
		kind, found := strings.CutSuffix(entry.Name(), oldSuffix)
		if !found || kind == "" {
			continue
		}
		if kind == oldTodosKind {
			kind = newTodosKind
		}
		from := filepath.Join(directory, entry.Name())
		to := filepath.Join(directory, kind+newSuffix)
		if exists(to) {
			return renamed, fmt.Errorf("both %s and %s exist; merge them by hand, then run %s again", from, to, newName)
		}
		if err := os.Rename(from, to); err != nil {
			return renamed, moveError(from, to, err)
		}
		renamed++
	}
	return renamed, nil
}

func rewriteConfiguration(path string) (string, error) {
	original, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !usesOldPlugin(original) {
		return "", nil
	}
	rewritten := rewriteLines(string(original))
	if rewritten == string(original) {
		return "", nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	backupPath := path + backupSuffix
	if !exists(backupPath) {
		if err := os.WriteFile(backupPath, original, info.Mode().Perm()); err != nil {
			return "", rewriteError(backupPath, err)
		}
	}
	if err := os.WriteFile(path, []byte(rewritten), info.Mode().Perm()); err != nil {
		return "", rewriteError(path, err)
	}
	return backupPath, nil
}

func rewriteError(path string, err error) error {
	return fmt.Errorf("could not write %s: %w; rename [%s] to [%s] and %q to %q in the configuration file by hand, then run %s again",
		path, err, oldPluginName, newPluginName, oldPluginName, newPluginName, newName)
}

func usesOldPlugin(text []byte) bool {
	var document map[string]any
	if _, err := toml.Decode(string(text), &document); err != nil {
		return false
	}
	if _, found := document[oldPluginName]; found {
		return true
	}
	plugins, _ := document["plugins"].([]any)
	return slices.Contains(plugins, any(oldPluginName))
}

func rewriteLines(text string) string {
	lines := strings.Split(text, "\n")
	for index, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		line = oldTableHeader.ReplaceAllString(line, "${1}"+newPluginName+"${2}")
		line = oldKey.ReplaceAllString(line, "${1}"+newPluginName+"${2}")
		line = oldQuotedName.ReplaceAllStringFunc(line, func(quoted string) string {
			return strings.Replace(quoted, oldPluginName, newPluginName, 1)
		})
		lines[index] = line
	}
	return strings.Join(lines, "\n")
}
