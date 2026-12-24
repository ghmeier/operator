package plugin

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/config/configtest"
	"github.com/ghmeier/operator/internal/shell"
)

func TestADirectoryThatDoesNotAnswerIsLeftOutWithTheTimeLimit(t *testing.T) {
	directory := t.TempDir()
	if err := os.Mkdir(filepath.Join(directory, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Each case returns what waits for the abandoned goroutine to be done with the replaced functions.
	cases := map[string]func() (finish func()){
		"looking at the directory": func() func() {
			release, done := make(chan struct{}), make(chan struct{})
			statDirectory = func(string) (fs.FileInfo, error) {
				defer close(done)
				<-release
				return nil, fs.ErrNotExist
			}
			return func() {
				close(release)
				<-done
			}
		},
		"asking git": func() func() {
			done := make(chan struct{})
			shell.RunInWithInputContext = func(ctx context.Context, _, _ string, _ ...string) ([]byte, error) {
				defer close(done)
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return func() { <-done }
		},
	}

	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			originalLimit, originalStat, originalRun := remoteTimeLimit, statDirectory, shell.RunInWithInputContext
			t.Cleanup(func() {
				remoteTimeLimit, statDirectory, shell.RunInWithInputContext = originalLimit, originalStat, originalRun
			})
			remoteTimeLimit = 20 * time.Millisecond
			finish := arrange()

			_, leftOut := (&Host{file: configtest.Load(t, "")}).readDirectory(config.RepositoryEntry{Directory: directory})
			finish()

			if leftOut == nil || !strings.Contains(leftOut.reason, "did not answer within 20ms") {
				t.Fatalf("left out = %+v", leftOut)
			}
		})
	}
}
