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
	oldQuotedName  = regexp.MustCompile(`(["'])` + oldPluginName + `(["'])`)
	oldQuotedKind  = regexp.MustCompile(`(["'])` + oldPluginName + `_`)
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
	var changes []string

	moved, err := moveDirectory(oldConfigurationDirectory, newConfigurationDirectory)
	if err != nil {
		return err
	}
	if moved {
		changes = append(changes, fmt.Sprintf("  configuration: %s -> %s", oldConfigurationDirectory, newConfigurationDirectory))
	}

	moved, err = moveDirectory(oldStateDirectory, newStateDirectory)
	if err != nil {
		return err
	}
	if moved {
		changes = append(changes, fmt.Sprintf("  state: %s -> %s", oldStateDirectory, newStateDirectory))
	}

	// State files are named after a hash of the configuration file's path, which moving the directory changed.
	renamed, err := renameStateFiles(
		newStateDirectory,
		plugin.StateFileName("", filepath.Join(oldConfigurationDirectory, configurationFileName)),
		plugin.StateFileName("", filepath.Join(newConfigurationDirectory, configurationFileName)),
	)
	if err != nil {
		return err
	}
	if renamed > 0 {
		changes = append(changes, fmt.Sprintf("  state files: %d renamed in %s to follow the configuration file", renamed, newStateDirectory))
	}

	backupPath, err := rewriteConfiguration(configurationPath)
	if err != nil {
		return err
	}
	if backupPath != "" {
		changes = append(changes, fmt.Sprintf("  %s: [%s] is now [%s], and %q names now read %q; the original is at %s",
			configurationPath, oldPluginName, newPluginName, oldPluginName, newPluginName, backupPath))
	}

	if os.Getenv("PRS_CONFIG") != "" && os.Getenv("OPR_CONFIG") == "" {
		changes = append(changes, "  PRS_CONFIG is no longer read; set OPR_CONFIG instead")
	}

	if len(changes) == 0 {
		return nil
	}
	lines := append([]string{fmt.Sprintf("Moved your %s setup to %s:", oldName, newName)}, changes...)
	lines = append(lines, fmt.Sprintf("Quit any %s that is still running; it no longer shares this setup.", oldName))
	if file, err := config.Load(configurationPath); err == nil && file.MCP.Address != "" {
		lines = append(lines,
			"Register the new tool server with Claude Code:",
			fmt.Sprintf("  claude mcp remove %s --scope user", oldName),
			fmt.Sprintf("  claude mcp add --transport http --scope user %s http://%s/mcp", newName, file.MCP.Address),
		)
	}
	_, err = fmt.Fprintln(out, strings.Join(lines, "\n"))
	return err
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
	if err != nil {
		return 0, nil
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
		line = oldQuotedKind.ReplaceAllString(line, "${1}"+newPluginName+"_")
		lines[index] = line
	}
	return strings.Join(lines, "\n")
}
