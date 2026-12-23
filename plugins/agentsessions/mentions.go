package agentsessions

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
)

var (
	pullRequestPattern = regexp.MustCompile(`github\.com/([A-Za-z0-9][A-Za-z0-9._-]*)/([A-Za-z0-9._-]+)/pull/(\d+)`)
	documentPattern    = regexp.MustCompile(`\.apl/([A-Za-z0-9_-]+/(?:[A-Za-z0-9_-][A-Za-z0-9._-]*/)*[A-Za-z0-9._-]+\.md)`)
)

type Mentions struct {
	pullRequests []PullRequestReference
	documents    []DocumentReference
}

func (mentions *Mentions) Add(text string) {
	for _, match := range pullRequestPattern.FindAllStringSubmatch(text, -1) {
		if number, err := strconv.Atoi(match[3]); err == nil {
			mentions.pullRequests = append(mentions.pullRequests, PullRequestReference{Repository: match[1] + "/" + match[2], Number: number})
		}
	}
	for _, match := range documentPattern.FindAllStringSubmatch(text, -1) {
		mentions.documents = append(mentions.documents, DocumentReference{File: match[1]})
	}
}

func (mentions *Mentions) PullRequests() []PullRequestReference {
	return latestFirst(mentions.pullRequests)
}

func (mentions *Mentions) Documents() []DocumentReference {
	return latestFirst(mentions.documents)
}

func latestFirst[Mention comparable](mentions []Mention) []Mention {
	seen := map[Mention]bool{}
	var latest []Mention
	for index := len(mentions) - 1; index >= 0; index-- {
		if !seen[mentions[index]] {
			seen[mentions[index]] = true
			latest = append(latest, mentions[index])
		}
	}
	return latest
}

func SkipToTail(file *os.File, reader *bufio.Reader, size, tail int64) error {
	if _, err := file.Seek(size-tail, io.SeekStart); err != nil {
		return err
	}
	reader.Reset(file)
	_, err := reader.ReadBytes('\n')
	if err == nil {
		_, err = reader.Peek(1)
	}
	if err != nil {
		return fmt.Errorf("the last %d bytes hold no whole line: %w", tail, err)
	}
	return nil
}
