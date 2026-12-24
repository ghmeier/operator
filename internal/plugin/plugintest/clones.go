package plugintest

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/shell"
)

func Clone(t *testing.T, directory string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(directory, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return directory
}

func ReplaceRemotes(t *testing.T, remotesByDirectory map[string]map[string]string) {
	t.Helper()
	original := shell.RunInWithInputContext
	shell.RunInWithInputContext = func(ctx context.Context, directory, input string, arguments ...string) ([]byte, error) {
		if len(arguments) < 2 || arguments[0] != "git" || arguments[1] != "remote" {
			return original(ctx, directory, input, arguments...)
		}
		remotes, known := remotesByDirectory[directory]
		switch {
		case !known:
			return nil, errors.New("fatal: not a git repository")
		case len(arguments) == 2:
			return []byte(strings.Join(slices.Sorted(maps.Keys(remotes)), "\n")), nil
		}
		return []byte(remotes[arguments[3]] + "\n"), nil
	}
	t.Cleanup(func() { shell.RunInWithInputContext = original })
}
