package codex

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/agentsessions"
)

func init() {
	agentsessions.RegisterProvider("codex", func(settings agentsessions.ProviderSettings) (agentsessions.Provider, error) {
		return provider{toolServerURL: settings.ToolServerURL, cache: newCache(), now: time.Now}, nil
	})
}

const (
	sessionWindow = 24 * time.Hour
	busyWindow    = 10 * time.Minute
)

type provider struct {
	toolServerURL string
	cache         *cache
	now           func() time.Time
}

func codexHome() (string, error) {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return home, nil
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(user, ".codex"), nil
}

func (provider) Available() bool {
	_, err := shell.LookPath("codex")
	return err == nil
}

func (provider) QueuesMessages() bool { return true }

func (provider) StartCommand(_, prompt string) []string {
	return []string{"codex", prompt}
}

func (provider) Send(session agentsessions.Session, message string) error {
	_, err := shell.Run("codex", "queue", "--thread", session.ID, "--message", message)
	return err
}

func (provider provider) Sessions() ([]agentsessions.Session, error) {
	home, err := codexHome()
	if err != nil {
		return nil, err
	}
	now := provider.now()
	names := provider.cache.sessionNames(filepath.Join(home, "session_index.jsonl"))
	var sessions []agentsessions.Session
	livePaths := map[string]bool{}
	for _, file := range recentRollouts(home, now) {
		livePaths[file.path] = true
		if session, keep := provider.describe(file, names, now); keep {
			sessions = append(sessions, session)
		}
	}
	provider.cache.retain(livePaths)
	return sessions, nil
}

type rolloutFile struct {
	path string
	info os.FileInfo
}

func recentRollouts(home string, now time.Time) []rolloutFile {
	cutoff := now.Add(-sessionWindow)
	var files []rolloutFile
	for day := cutoff.AddDate(0, 0, -1); !day.After(now.AddDate(0, 0, 1)); day = day.AddDate(0, 0, 1) {
		matches, err := filepath.Glob(filepath.Join(home, "sessions", day.Format("2006"), day.Format("01"), day.Format("02"), "rollout-*.jsonl"))
		if err != nil {
			continue
		}
		for _, path := range matches {
			if info, err := os.Stat(path); err == nil && info.ModTime().After(cutoff) {
				files = append(files, rolloutFile{path: path, info: info})
			}
		}
	}
	slices.SortFunc(files, func(left, right rolloutFile) int { return strings.Compare(left.path, right.path) })
	return files
}

func (provider provider) describe(file rolloutFile, names map[string]string, now time.Time) (agentsessions.Session, bool) {
	rollout, err := provider.cache.rollout(file.path, file.info)
	if err != nil || !rollout.personal {
		return agentsessions.Session{}, false
	}
	name := names[rollout.id]
	if name == "" {
		name = rollout.id
	}
	status := agentsessions.StatusIdle
	if rollout.turnOpen && now.Sub(file.info.ModTime()) < busyWindow {
		status = agentsessions.StatusBusy
	}
	var limitedUntil time.Time
	if rollout.limited {
		limitedUntil = rollout.limitedUntil()
	}
	return agentsessions.Session{
		ID:           rollout.id,
		Name:         name,
		Repository:   rollout.repository,
		Branch:       rollout.branch,
		Status:       status,
		LastActive:   rollout.lastActive,
		PullRequests: rollout.pullRequests,
		WorksOn:      rollout.pullRequests,
		Documents:    rollout.documents,
		LastReply:    rollout.lastReply,
		Directory:    rollout.directory,
		Limited:      rollout.limited,
		LimitedUntil: limitedUntil,
	}, true
}

func repositoryName(repositoryURL, directory string) string {
	trimmed := strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(repositoryURL), "/"), ".git")
	if trimmed != "" {
		return trimmed[strings.LastIndexAny(trimmed, "/:")+1:]
	}
	if directory == "" {
		return ""
	}
	return filepath.Base(directory)
}
