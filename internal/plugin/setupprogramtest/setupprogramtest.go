package setupprogramtest

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
)

func Run(t *testing.T, programs []plugin.SetupProgram, typed string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(`plugins = ["using"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	streams := plugin.SetupStreams{Input: strings.NewReader(typed), Output: &output, ErrorOutput: &output, Interactive: true}
	plugin.WriteSetup(streams, path, []plugin.Plugin{using(programs)})
	return output.String()
}

type using []plugin.SetupProgram

func (using) Name() string { return "using" }

func (using) Flags(*flag.FlagSet) {}

func (programs using) SetupPrograms() []plugin.SetupProgram { return programs }

func (programs using) Setup(host *plugin.Host) error {
	host.AddChecksOf(programs)
	return nil
}
