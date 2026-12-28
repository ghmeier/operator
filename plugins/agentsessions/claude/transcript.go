package claude

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ghmeier/operator/plugins/agentsessions"
)

const transcriptTail = 2 << 20

type transcript struct {
	directory, branch string
	lastActive        time.Time
	limited           bool
	limitedUntil      time.Time
	lastReply         agentsessions.Reply
	pullRequests      []agentsessions.PullRequestReference
	worksOn           []agentsessions.PullRequestReference
	documents         []agentsessions.DocumentReference
}

type transcriptEntry struct {
	Type      string `json:"type"`
	Directory string `json:"cwd"`
	Branch    string `json:"gitBranch"`
	Timestamp string `json:"timestamp"`
	// IsVirtual and IsMeta mark entries that Claude Code wrote itself rather than the conversation.
	IsVirtual       bool   `json:"isVirtual"`
	IsMeta          bool   `json:"isMeta"`
	PullRequestLink string `json:"prUrl"`
	Message         struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func (entry transcriptEntry) conversationText() string {
	if (entry.Type != "user" && entry.Type != "assistant") || entry.IsVirtual || entry.IsMeta {
		return ""
	}
	var text string
	if json.Unmarshal(entry.Message.Content, &text) == nil {
		return text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(entry.Message.Content, &blocks) != nil {
		return ""
	}
	var said []string
	for _, block := range blocks {
		if block.Type == "text" {
			said = append(said, block.Text)
		}
	}
	return strings.Join(said, "\n")
}

// Claude Code does not document the pr-link record, which it writes mostly when a session creates, pushes to,
// or edits a pull request.
func (entry transcriptEntry) linkedPullRequest() string {
	if entry.Type != "pr-link" {
		return ""
	}
	return entry.PullRequestLink
}

func (entry transcriptEntry) mentionedText() string {
	return cmp.Or(entry.linkedPullRequest(), entry.conversationText())
}

// The name of a transcript's directory follows an undocumented rule, so the file is found by session id.
func findTranscript(cache *discoveryCache, sessionID string) (string, error) {
	if path, found := cache.path(sessionID); found {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}
	home, err := homeDirectory()
	if err != nil {
		return "", err
	}
	matches, err := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", sessionID+".jsonl"))
	if err != nil {
		return "", err
	}
	if len(matches) == 0 {
		return "", errors.New("no transcript")
	}
	cache.rememberPath(sessionID, matches[0])
	return matches[0], nil
}

var openTranscript = os.Open

func scanTranscript(cache *discoveryCache, sessionID string) (transcript, error) {
	path, err := findTranscript(cache, sessionID)
	if err != nil {
		return transcript{}, err
	}
	before, err := os.Stat(path)
	if err != nil {
		return transcript{}, err
	}
	if scanned, found := cache.scan(path, before.Size(), before.ModTime()); found {
		return scanned, nil
	}
	scanned, err := readTranscript(path)
	if err != nil {
		return transcript{}, err
	}
	cache.rememberScan(path, before.Size(), before.ModTime(), scanned)
	return scanned, nil
}

func readTranscript(path string) (transcript, error) {
	file, err := openTranscript(path)
	if err != nil {
		return transcript{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return transcript{}, err
	}
	reader := bufio.NewReader(file)
	if info.Size() > transcriptTail {
		if err := agentsessions.SkipToTail(file, reader, info.Size(), transcriptTail); err != nil {
			return transcript{}, err
		}
	}

	var scanned transcript
	var mentions, links agentsessions.Mentions
	for {
		line, err := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var entry transcriptEntry
			if json.Unmarshal(line, &entry) == nil {
				scanned.read(entry)
				mentions.Add(entry.mentionedText())
				links.Add(entry.linkedPullRequest())
			}
		}
		if err != nil {
			break
		}
	}
	scanned.pullRequests = mentions.PullRequests()
	scanned.worksOn = links.PullRequests()
	scanned.documents = mentions.Documents()
	return scanned, nil
}

const limitMessageLength = 300

var limitPhrases = []string{"usage limit", "limit reached", "hit your limit"}

var limitResetPattern = regexp.MustCompile(`(?i)limit reached\|(\d{9,})`)

func limitIn(text string) (limited bool, resetsAt time.Time) {
	lowered := strings.ToLower(text)
	if len(text) > limitMessageLength || !slices.ContainsFunc(limitPhrases, func(phrase string) bool { return strings.Contains(lowered, phrase) }) {
		return false, time.Time{}
	}
	if found := limitResetPattern.FindStringSubmatch(text); found != nil {
		if seconds, err := strconv.ParseInt(found[1], 10, 64); err == nil {
			return true, time.Unix(seconds, 0)
		}
	}
	return true, time.Time{}
}

func (scanned *transcript) rememberReply(timestamp, text string) {
	if stamp, err := time.Parse(time.RFC3339Nano, timestamp); err == nil && strings.TrimSpace(text) != "" {
		scanned.lastReply = agentsessions.Reply{Text: text, At: stamp}
	}
}

func (scanned *transcript) read(entry transcriptEntry) {
	if (entry.Type == "user" || entry.Type == "assistant") && !entry.IsVirtual && !entry.IsMeta {
		scanned.limited, scanned.limitedUntil = false, time.Time{}
		if entry.Type == "assistant" {
			text := entry.conversationText()
			scanned.limited, scanned.limitedUntil = limitIn(text)
			if !scanned.limited {
				scanned.rememberReply(entry.Timestamp, text)
			}
		}
	}
	if entry.Directory != "" {
		scanned.directory, scanned.branch = entry.Directory, entry.Branch
	}
	if stamp, err := time.Parse(time.RFC3339Nano, entry.Timestamp); err == nil && stamp.After(scanned.lastActive) {
		scanned.lastActive = stamp
	}
}
