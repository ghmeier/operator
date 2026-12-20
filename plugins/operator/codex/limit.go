package codex

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var errUsageLimit = errors.New("codex reached its usage limit")

func isUsageLimit(text string) bool {
	text = strings.ToLower(text)
	return strings.Contains(text, "usage limit") || strings.Contains(text, "usage_limit_reached")
}

var codexHome = func() string {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return home
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(userHome, ".codex")
}

type rolloutLine struct {
	Payload struct {
		Type       string `json:"type"`
		RateLimits *struct {
			Primary   *rateWindow `json:"primary"`
			Secondary *rateWindow `json:"secondary"`
		} `json:"rate_limits"`
	} `json:"payload"`
}

type rateWindow struct {
	UsedPercent float64 `json:"used_percent"`
	ResetsAt    int64   `json:"resets_at"`
}

const nearlyFullPercent = 99

// The error text only gives a time formatted for people, so the reset comes from the
// rate limits that codex records in the thread's rollout file.
func limitResetsAt(threadID string) time.Time {
	home := codexHome()
	if threadID == "" || home == "" {
		return time.Time{}
	}
	paths, err := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*-"+threadID+".jsonl"))
	if err != nil || len(paths) == 0 {
		return time.Time{}
	}
	text, err := os.ReadFile(paths[len(paths)-1])
	if err != nil {
		return time.Time{}
	}
	var newest []*rateWindow
	scanner := bufio.NewScanner(bytes.NewReader(text))
	scanner.Buffer(nil, 16<<20)
	for scanner.Scan() {
		var line rolloutLine
		if json.Unmarshal(scanner.Bytes(), &line) != nil || line.Payload.Type != "token_count" || line.Payload.RateLimits == nil {
			continue
		}
		newest = []*rateWindow{line.Payload.RateLimits.Primary, line.Payload.RateLimits.Secondary}
	}
	return pickReset(newest)
}

func pickReset(windows []*rateWindow) time.Time {
	var full, all int64
	for _, window := range windows {
		if window == nil || window.ResetsAt <= 0 {
			continue
		}
		all = max(all, window.ResetsAt)
		if window.UsedPercent >= nearlyFullPercent {
			full = max(full, window.ResetsAt)
		}
	}
	if full == 0 {
		full = all
	}
	if full == 0 {
		return time.Time{}
	}
	return time.Unix(full, 0)
}
