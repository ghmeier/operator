package requests

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
	"github.com/ghmeier/operator/plugins/pullrequests"
)

const (
	pullRequestsHeader    = "Pull requests"
	shownPullRequestLimit = 3
)

type linkKey struct {
	key           string
	keyRepository string
}

func pullRequestsColumn(rowsOf func(boardName string) []plugin.Row) plugin.Column {
	var scanned []plugin.Row
	numbersByKey := map[linkKey][]int{}
	return plugin.Column{
		Header: pullRequestsHeader,
		Cell: func(row plugin.Row, _ any) []ui.Segment {
			if loaded := rowsOf(pullrequests.BoardName); !sameSlice(loaded, scanned) {
				scanned = loaded
				clear(numbersByKey)
			}
			request := requestOf(row)
			key := linkKey{key: request.Key, keyRepository: request.KeyRepository}
			numbers, known := numbersByKey[key]
			if !known {
				numbers = pullRequestsNaming(request, scanned)
				numbersByKey[key] = numbers
			}
			return numberSegments(numbers)
		},
	}
}

func sameSlice(first, second []plugin.Row) bool {
	return len(first) == len(second) && (len(first) == 0 || &first[0] == &second[0])
}

func pullRequestsNaming(request Request, rows []plugin.Row) []int {
	var numbers []int
	for _, row := range rows {
		pullRequestRow, isPullRequest := row.(pullrequests.Row)
		if !isPullRequest {
			continue
		}
		pullRequest := pullRequestRow.PullRequest
		if request.IsNamedIn(pullRequest.Repository.FullName(), pullRequest.HeadBranch) {
			numbers = append(numbers, pullRequest.Number)
		}
	}
	slices.Sort(numbers)
	return numbers
}

func numberSegments(numbers []int) []ui.Segment {
	if len(numbers) == 0 {
		return nil
	}
	shown := make([]string, min(len(numbers), shownPullRequestLimit))
	for index := range shown {
		shown[index] = fmt.Sprintf("#%d", numbers[index])
	}
	segments := ui.PlainSegments(strings.Join(shown, " "))
	if rest := len(numbers) - len(shown); rest > 0 {
		segments = append(segments, ui.Segment{Text: fmt.Sprintf(" +%d", rest), Style: ui.DimStyle})
	}
	return segments
}
