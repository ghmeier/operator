package setupprogramtest

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func Run(t *testing.T, programs []plugin.SetupProgram, accepted ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(`plugins = ["using"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	answers := make([]plugintest.SetupAnswer, len(accepted))
	for index, question := range accepted {
		answers[index] = plugintest.SetupAnswer{Question: question, Answer: true}
	}
	var output strings.Builder
	streams := plugin.SetupStreams{Output: &output, ErrorOutput: &output, Questions: plugintest.AnswerSetup[plugin.SetupOption](t, answers...)}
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
