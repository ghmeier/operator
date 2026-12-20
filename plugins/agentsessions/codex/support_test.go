package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentsessions"
)

var now = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

type fakeCodex struct {
	home     string
	commands [][]string
}

func installFakeCodex(t *testing.T) *fakeCodex {
	t.Helper()
	fake := &fakeCodex{home: t.TempDir()}
	t.Setenv("CODEX_HOME", fake.home)
	original := shell.Run
	t.Cleanup(func() { shell.Run = original })
	shell.Run = func(arguments ...string) ([]byte, error) {
		fake.commands = append(fake.commands, arguments)
		return []byte("Queued message m1 for thread t1.\n"), nil
	}
	return fake
}

func listSessions(t *testing.T) []agentsessions.Session {
	t.Helper()
	found, err := provider{cache: newCache(), now: func() time.Time { return now }}.Sessions()
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func rolloutRecord(kind string, at time.Time, payload map[string]any) string {
	line, _ := json.Marshal(map[string]any{"timestamp": at.Format("2006-01-02T15:04:05.000Z"), "type": kind, "payload": payload})
	return string(line)
}

func metaRecord(id, source any, directory, branch, repositoryURL string, at time.Time) string {
	git := map[string]any{"branch": branch}
	if repositoryURL != "" {
		git["repository_url"] = repositoryURL
	}
	return rolloutRecord("session_meta", at, map[string]any{"id": id, "cwd": directory, "source": source, "originator": "codex-tui", "git": git})
}

func eventRecord(kind string, at time.Time) string {
	return rolloutRecord("event_msg", at, map[string]any{"type": kind, "turn_id": "turn-1"})
}

func messageRecord(role, text string, at time.Time) string {
	contentType := "input_text"
	if role == "assistant" {
		contentType = "output_text"
	}
	return rolloutRecord("response_item", at, map[string]any{"type": "message", "role": role, "content": []map[string]any{{"type": contentType, "text": text}}})
}

func (fake *fakeCodex) writeRollout(t *testing.T, id string, modified time.Time, lines ...string) {
	t.Helper()
	directory := filepath.Join(fake.home, "sessions", modified.Format("2006"), modified.Format("01"), modified.Format("02"))
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "rollout-"+modified.Format("2006-01-02T15-04-05")+"-"+id+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
}

func (fake *fakeCodex) writeIndex(t *testing.T, lines ...string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(fake.home, "session_index.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func indexLine(id, name string) string {
	line, _ := json.Marshal(map[string]any{"id": id, "thread_name": name, "updated_at": now.Format(time.RFC3339Nano)})
	return string(line)
}

func errorRecord(code string, at time.Time) string {
	return rolloutRecord("event_msg", at, map[string]any{"type": "error", "message": "You've hit your usage limit.", "codex_error_info": code})
}

func tokenCountRecord(reachedType any, at time.Time, windows ...map[string]any) string {
	limits := map[string]any{"limit_id": "codex", "rate_limit_reached_type": reachedType, "primary": nil, "secondary": nil}
	for index, window := range windows {
		limits[[]string{"primary", "secondary"}[index]] = window
	}
	return rolloutRecord("event_msg", at, map[string]any{"type": "token_count", "rate_limits": limits})
}
