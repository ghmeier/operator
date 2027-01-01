package portable

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentsessions/agentsession"
	"github.com/ghmeier/operator/plugins/operator"
)

func TestHarnesses(t *testing.T) {
	previous := shell.RunInWithInputContext
	defer func() { shell.RunInWithInputContext = previous }()
	for _, h := range harnesses {
		s := session{Agent: agentsession.Agent(h.name), command: h.interactive}
		prompt := "do this\n$(literal)"
		want := []string{"pi", prompt}
		if h.name == "antigravity" {
			want = []string{"agy", "-i", prompt}
		}
		if !s.QueuesMessages() || !slices.Equal(s.StartCommand("", prompt), want) {
			t.Fatal(s.StartCommand("", prompt))
		}
		settings := operator.ProviderSettings{Model: "small", ToolServerURL: "http://localhost/mcp", Instructions: func() (string, error) { return "instructions", nil }}
		w, err := newWorker(h.name, h.print, settings)
		if err != nil {
			t.Fatal(err)
		}
		shell.RunInWithInputContext = func(ctx context.Context, dir, input string, args ...string) ([]byte, error) {
			if _, err := os.Stat(dir); err != nil {
				t.Fatal(err)
			}
			n := len(args)
			if args[0] != want[0] || args[1] != "--model" || args[2] != "small" || args[n-2] != "-p" || !strings.HasSuffix(args[n-1], prompt) || !strings.Contains(args[n-1], "instructions") || input != "" {
				t.Fatal(args)
			}
			if h.name == "pi" && !strings.Contains(strings.Join(args, " "), "--no-extensions -e builtin:mcp") {
				t.Fatal("the user's extensions would run in every turn", args)
			}
			return []byte("reply\n"), nil
		}
		reply, err := w.Wake(t.Context(), prompt)
		if err != nil || reply.Provider != h.name || reply.Text != "reply" {
			t.Fatal(reply, err)
		}
	}
}

func TestOnlyPiTakesAnEffort(t *testing.T) {
	settings := operator.ProviderSettings{Effort: "max", Instructions: func() (string, error) { return "", nil }}

	worker, err := newWorker("pi", []string{"pi", "-p"}, settings)
	_, antigravityErr := newWorker("antigravity", []string{"agy", "-p"}, settings)

	if err != nil || !slices.Equal(worker.command, []string{"pi", "--thinking", settings.Effort, "-p"}) {
		t.Fatal(worker.command, err)
	}
	if antigravityErr == nil {
		t.Fatal("accepted an effort for Antigravity")
	}
}

func TestExternal(t *testing.T) {
	settings := operator.ProviderSettings{Instructions: func() (string, error) { return "instructions", nil }}
	if _, err := newWorker("external", nil, settings); err == nil {
		t.Fatal("accepted empty command")
	}
	w, err := newWorker("external", []string{"cat"}, settings)
	if err != nil {
		t.Fatal(err)
	}
	reply, err := w.Wake(t.Context(), "a\nb")
	if err != nil || !strings.HasSuffix(reply.Text, "a\nb") {
		t.Fatal(reply, err)
	}
	w.command = []string{"true"}
	if _, err := w.Wake(t.Context(), "test"); err == nil {
		t.Fatal("accepted empty output")
	}
	failure := errors.New("instructions missing")
	w.settings.Instructions = func() (string, error) { return "", failure }
	if _, err := w.Wake(t.Context(), "test"); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestServerSetup(t *testing.T) {
	for _, program := range []string{"pi", "agy"} {
		path := t.TempDir() + "/config.json"
		url := "http://localhost/mcp"
		add := []string{program, "mcp", "add"}
		if got := inspectServer(path, url, add); len(got.FixCommands) != 1 {
			t.Fatal(got)
		}
		for _, data := range []string{`bad json`, `{"mcpServers":{"opr":{"url":"other"}}}`, `{"mcpServers":{"opr":{"url":"http://localhost/mcp","disabled":true}}}`} {
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if got := inspectServer(path, url, add); got.Severity != plugin.Warning || len(got.FixCommands) != 0 {
				t.Fatal(got)
			}
		}
		entry := `{"serverUrl":"http://localhost/mcp"}`
		if program == "pi" {
			entry = `{"url":"http://localhost/mcp","exposure":"direct"}`
		}
		if err := os.WriteFile(path, []byte(`{"mcpServers":{"opr":`+entry+`}}`), 0600); err != nil {
			t.Fatal(err)
		}
		if got := inspectServer(path, url, add); got.Severity != plugin.Passed {
			t.Fatal(got)
		}
	}
}
