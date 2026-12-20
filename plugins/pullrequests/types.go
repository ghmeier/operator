package pullrequests

import (
	"fmt"
	"strings"
	"time"
)

type Repository struct {
	Owner string
	Name  string
}

func (repository Repository) FullName() string {
	return repository.Owner + "/" + repository.Name
}

type CIState int

const (
	CIStateNone CIState = iota
	CIStatePassing
	CIStateFailing
	CIStateRunning
)

type ReviewDecision int

const (
	ReviewDecisionNone ReviewDecision = iota
	ReviewDecisionApproved
	ReviewDecisionChangesRequested
)

type MergeState int

const (
	MergeStateUnknown MergeState = iota
	MergeStateReady
	MergeStateConflicting
	MergeStateBehind
	MergeStateBlocked
	MergeStateDraft
)

func (state MergeState) String() string {
	switch state {
	case MergeStateReady:
		return "ready"
	case MergeStateConflicting:
		return "conflicting"
	case MergeStateBehind:
		return "behind"
	case MergeStateBlocked:
		return "blocked"
	case MergeStateDraft:
		return "draft"
	}
	return "unknown"
}

type LineCount struct {
	Additions int
	Deletions int
}

type Reviewer struct {
	Login string
	Team  bool
}

type Description struct {
	Title string
	Body  string
}

type PullRequest struct {
	Repository              Repository
	Number                  int
	Title                   string
	URL                     string
	Author                  string
	IsBot                   bool
	IsDraft                 bool
	HeadCommit              string
	HeadBranch              string
	BaseBranch              string
	HeadInAnotherRepository bool
	MergeState              MergeState
	AutoMerge               bool
	InMergeQueue            bool
	Merged                  bool
	ReviewDecision          ReviewDecision
	UpdatedAt               time.Time
	RequestedUsers          []string
	RequestedTeams          []string
	Labels                  []string
}

func (pullRequest PullRequest) HasConflicts() bool {
	return pullRequest.MergeState == MergeStateConflicting
}

func (pullRequest PullRequest) MessagePrefill() string {
	repository := pullRequest.Repository
	return fmt.Sprintf("About pull request %s/%s#%d: %s\nURL: %s\nBranch: %s\n\n",
		repository.Owner, repository.Name, pullRequest.Number, pullRequest.Title, pullRequest.URL, pullRequest.HeadBranch)
}

type TimelineKind int

const (
	TimelineComment TimelineKind = iota
	TimelineDiffComment
	TimelineDiffReply
	TimelineReview
	TimelineReadyForReview
	TimelineConvertedToDraft
	TimelineReviewRequested
	TimelineAutoMergeEnabled
	TimelineAutoMergeDisabled
)

type TimelineItem struct {
	ID          string
	PullRequest string
	Repository  Repository
	Number      int
	Kind        TimelineKind
	Actor       string
	ActorIsBot  bool
	Review      ReviewState
	Subject     string
	Time        time.Time
}

func (pullRequest PullRequest) isBranchOnly() bool {
	return pullRequest.URL == "" && pullRequest.HeadBranch != ""
}

func (pullRequest PullRequest) partIdentity() string {
	if pullRequest.isBranchOnly() {
		return pullRequest.Repository.FullName() + " branch " + pullRequest.HeadBranch
	}
	return pullRequest.URL
}

func (pr PullRequest) Label() string {
	return fmt.Sprintf("%s #%d", pr.Repository.Name, pr.Number)
}

type CommentSide int

const (
	CommentSideNew CommentSide = iota
	CommentSideOld
)

type CommentTarget struct {
	Path         string
	Line         int
	Side         CommentSide
	WholeFile    bool
	ReplyTo      int64
	ReplyAuthor  string
	Conversation bool
}

const CommentKind = "comment"

type Comment struct {
	PullRequest PullRequest
	Target      CommentTarget
	Body        string
}

func (comment Comment) Message() string {
	prefill := comment.PullRequest.MessagePrefill()
	if comment.PullRequest.isBranchOnly() {
		prefill = fmt.Sprintf("About branch %s of %s, which has no pull request\nCommit: %s\n", comment.PullRequest.HeadBranch, comment.PullRequest.Repository.Name, comment.PullRequest.HeadCommit)
	}
	return strings.TrimRight(prefill, "\n") + "\n" + commentLines(comment.Target) + "\n\n" + comment.Body
}

func commentLines(target CommentTarget) string {
	if target.Conversation {
		if target.ReplyAuthor != "" {
			return "Comment on the conversation, in reply to " + target.ReplyAuthor
		}
		return "Comment on the conversation"
	}
	lines := fmt.Sprintf("File: %s (whole file)", target.Path)
	if !target.WholeFile {
		side := "new"
		if target.Side == CommentSideOld {
			side = "old"
		}
		lines = fmt.Sprintf("File: %s, line %d (%s side)", target.Path, target.Line, side)
	}
	if target.ReplyTo != 0 {
		lines += fmt.Sprintf("\nIn reply to %s's comment", target.ReplyAuthor)
	}
	return lines
}

func (target CommentTarget) label() string {
	if target.Conversation {
		return "the conversation"
	}
	if target.WholeFile {
		return target.Path + " (whole file)"
	}
	version := "new"
	if target.Side == CommentSideOld {
		version = "old"
	}
	return fmt.Sprintf("%s line %d (%s)", target.Path, target.Line, version)
}

type ReviewEvent int

const (
	ReviewEventApprove ReviewEvent = iota
	ReviewEventRequestChanges
	ReviewEventComment
)

type ReviewState int

const (
	ReviewStateNone ReviewState = iota
	ReviewStateApproved
	ReviewStateChangesRequested
	ReviewStateCommented
)

type ConversationEntry struct {
	Author  string
	Body    string
	Created time.Time
	Review  ReviewState
}

type DraftComment struct {
	Path      string
	Line      int
	Side      CommentSide
	WholeFile bool
	Body      string
	Commit    string
}

type Review struct {
	Event    ReviewEvent
	Body     string
	Comments []DraftComment
	Commit   string
}

type ReviewComment struct {
	ID        int64
	InReplyTo int64
	Path      string
	Line      int
	Side      CommentSide
	WholeFile bool
	Author    string
	Body      string
	CreatedAt time.Time
}
