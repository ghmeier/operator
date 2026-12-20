package codex

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ghmeier/operator/plugins/agentsessions"
)

const rolloutTail = 2 << 20

type rollout struct {
	personal               bool
	id, repository, branch string
	lastActive             time.Time
	turnOpen               bool
	pullRequests           []agentsessions.PullRequestReference
	documents              []agentsessions.DocumentReference
}

type record struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	Payload   json.RawMessage `json:"payload"`
}

type sessionMeta struct {
	ID     string          `json:"id"`
	Cwd    string          `json:"cwd"`
	Source json.RawMessage `json:"source"`
	Git    struct {
		Branch        string `json:"branch"`
		RepositoryURL string `json:"repository_url"`
	} `json:"git"`
}

type payload struct {
	Type    string `json:"type"`
	Role    string `json:"role"`
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
}

func (item payload) conversationText() string {
	if item.Type != "message" || (item.Role != "user" && item.Role != "assistant") {
		return ""
	}
	var said []string
	for _, block := range item.Content {
		said = append(said, block.Text)
	}
	return strings.Join(said, "\n")
}

func readRollout(path string) (rollout, error) {
	file, err := os.Open(path)
	if err != nil {
		return rollout{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return rollout{}, err
	}
	reader := bufio.NewReader(file)
	scanned, err := readHeader(reader, path)
	if err != nil || !scanned.personal {
		return scanned, err
	}
	if info.Size() > rolloutTail {
		if err := agentsessions.SkipToTail(file, reader, info.Size(), rolloutTail); err != nil {
			return rollout{}, err
		}
	}
	scanned.readEntries(reader)
	return scanned, nil
}

func readHeader(reader *bufio.Reader, path string) (rollout, error) {
	first, err := reader.ReadBytes('\n')
	if err != nil && len(first) == 0 {
		return rollout{}, fmt.Errorf("the rollout %s is empty", path)
	}
	var header record
	var meta sessionMeta
	if json.Unmarshal(first, &header) != nil || header.Type != "session_meta" || json.Unmarshal(header.Payload, &meta) != nil {
		return rollout{}, fmt.Errorf("the rollout %s does not start with session_meta", path)
	}
	started := rollout{id: meta.ID, branch: meta.Git.Branch, repository: repositoryName(meta.Git.RepositoryURL, meta.Cwd)}
	var source string
	started.personal = json.Unmarshal(meta.Source, &source) == nil && (source == "cli" || source == "vscode")
	return started, nil
}

func (scanned *rollout) readEntries(reader *bufio.Reader) {
	var mentions agentsessions.Mentions
	for {
		line, err := reader.ReadBytes('\n')
		var entry record
		if json.Unmarshal(line, &entry) == nil {
			if stamp, err := time.Parse(time.RFC3339Nano, entry.Timestamp); err == nil && stamp.After(scanned.lastActive) {
				scanned.lastActive = stamp
			}
			mentions.Add(scanned.readItem(entry))
		}
		if err != nil {
			break
		}
	}
	scanned.pullRequests = mentions.PullRequests()
	scanned.documents = mentions.Documents()
}

func (scanned *rollout) readItem(entry record) string {
	var item payload
	if (entry.Type != "event_msg" && entry.Type != "response_item") || json.Unmarshal(entry.Payload, &item) != nil {
		return ""
	}
	switch {
	case entry.Type == "event_msg" && item.Type == "task_started":
		scanned.turnOpen = true
	case entry.Type == "event_msg" && item.Type == "task_complete":
		scanned.turnOpen = false
	case entry.Type == "response_item":
		return item.conversationText()
	}
	return ""
}

func sessionNamesIn(path string) map[string]string {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	names := map[string]string{}
	for _, line := range bytes.Split(content, []byte("\n")) {
		var entry struct {
			ID         string `json:"id"`
			ThreadName string `json:"thread_name"`
		}
		if json.Unmarshal(line, &entry) == nil && entry.ID != "" && entry.ThreadName != "" {
			names[entry.ID] = entry.ThreadName
		}
	}
	return names
}
