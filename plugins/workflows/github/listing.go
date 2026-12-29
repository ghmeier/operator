package github

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/workflows"
)

// A request that sends the entity tag and gets 304 back does not count against the rate limit.
type keptListing struct {
	etag string
	runs []workflows.Run
}

type response struct {
	etag string
	body []byte
}

func parseResponse(output []byte) (response, error) {
	head, body, found := splitHead(output)
	if !found {
		return response{}, errors.New("gh printed no headers")
	}
	lines := strings.Split(string(head), "\n")
	if !strings.HasPrefix(lines[0], "HTTP/") {
		return response{}, fmt.Errorf("gh printed an unexpected status line %q", strings.TrimSpace(lines[0]))
	}
	parsed := response{body: body}
	for _, line := range lines[1:] {
		name, value, _ := strings.Cut(strings.TrimSpace(line), ":")
		if strings.EqualFold(name, "etag") {
			parsed.etag = strings.TrimSpace(value)
		}
	}
	return parsed, nil
}

func splitHead(output []byte) (head, body []byte, found bool) {
	// A program between gh and this one may rewrite gh's CRLF line endings.
	for _, separator := range []string{"\r\n\r\n", "\n\n"} {
		if head, body, found = bytes.Cut(output, []byte(separator)); found {
			return head, body, true
		}
	}
	return nil, nil, false
}

// gh reports a 304 only as a one-line message that ends with the status.
func isNotModified(err error) bool {
	message := strings.TrimSpace(err.Error())
	return !strings.Contains(message, "\n") &&
		(strings.HasSuffix(message, "HTTP 304") || strings.HasSuffix(message, "HTTP 304)"))
}

func (github *provider) listingRuns(repository workflows.Repository, endpoint string) ([]workflows.Run, error) {
	github.mutex.Lock()
	kept, hasKept := github.keptListings[endpoint]
	github.mutex.Unlock()

	arguments := []string{"gh", "api", "-i"}
	if hasKept {
		arguments = append(arguments, "-H", "If-None-Match: "+kept.etag)
	}
	output, err := shell.Run(append(arguments, endpoint)...)
	if err != nil {
		if hasKept && isNotModified(err) {
			return slices.Clone(kept.runs), nil
		}
		return nil, err
	}
	answer, err := parseResponse(output)
	if err != nil {
		return nil, err
	}
	runs, err := parseRuns(repository, answer.body)
	if err != nil {
		return nil, err
	}
	if answer.etag != "" {
		github.mutex.Lock()
		github.keptListings[endpoint] = keptListing{etag: answer.etag, runs: runs}
		github.mutex.Unlock()
	}
	return slices.Clone(runs), nil
}
