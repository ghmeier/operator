package agentsessions

import (
	"time"
)

type Status string

const (
	StatusIdle    Status = "idle"
	StatusBusy    Status = "busy"
	StatusBlocked Status = "blocked"
	StatusUnknown Status = "unknown"
)

type PullRequestReference struct {
	Repository string `json:"repository"`
	Number     int    `json:"number"`
}

type BranchReference struct {
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
}

type DocumentReference struct {
	Repository string `json:"repository"`
	File       string `json:"file"`
}

func (reference DocumentReference) String() string {
	if reference.Repository == "" {
		return reference.File
	}
	return reference.Repository + ":" + reference.File
}

type Reply struct {
	Text string
	At   time.Time
}

type ChatMessage struct {
	FromPerson bool
	Sender     string
	Text       string
	At         time.Time
}

type ChatUpdate struct {
	Message *ChatMessage
	Status  Status
	Detail  string
}

type Session struct {
	Provider        string
	ID              string
	Name            string
	Repository      string
	Branch          string
	Status          Status
	WaitingFor      string
	LastActive      time.Time
	PullRequests    []PullRequestReference
	WorksOn         []PullRequestReference
	Documents       []DocumentReference
	ClaimedBranches []BranchReference
	URL             string
	LastReply       Reply
	Directory       string
	Limited         bool
	LimitedUntil    time.Time
}
