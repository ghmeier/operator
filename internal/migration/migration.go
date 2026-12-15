package migration

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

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

var (
	oldTableHeader = regexp.MustCompile(`^(\s*\[\[?\s*)` + oldPluginName + `(\s*[\].])`)
	oldQuotedName  = regexp.MustCompile(`(["'])` + oldPluginName + `(["']|_)`)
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
		func() (string, error) { return legacyEnvironmentStep(), nil },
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
	if len(changes) == 0 {
		return nil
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

func legacyEnvironmentStep() string {
	if os.Getenv("PRS_CONFIG") != "" && os.Getenv("OPR_CONFIG") == "" {
		return "  PRS_CONFIG is no longer read; set OPR_CONFIG instead"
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

func moveDirectory(from, to string) (bool, error) {
	if !exists(from) || exists(to) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return false, moveError(from, to, err)
	}
	if err := os.Rename(from, to); err != nil {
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
			continue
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
			return "", err
		}
	}
	if err := os.WriteFile(path, []byte(rewritten), info.Mode().Perm()); err != nil {
		return "", err
	}
	return backupPath, nil
}

func rewriteLines(text string) string {
	lines := strings.Split(text, "\n")
	for index, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		line = oldTableHeader.ReplaceAllString(line, "${1}"+newPluginName+"${2}")
		line = oldQuotedName.ReplaceAllString(line, "${1}"+newPluginName+"${2}")
		lines[index] = line
	}
	return strings.Join(lines, "\n")
}
