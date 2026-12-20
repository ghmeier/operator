package pullrequests

import (
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
)

type tier string

const (
	tierMyDrafts         tier = "my_drafts"
	tierMyAwaitingReview tier = "my_awaiting_review"
	tierMyReviewed       tier = "my_reviewed"
	tierReviewRequested  tier = "review_requested"
	tierOthers           tier = "others"
	tierOthersDrafts     tier = "others_drafts"
)

var allTiers = []tier{tierMyDrafts, tierMyAwaitingReview, tierMyReviewed, tierReviewRequested, tierOthers, tierOthersDrafts}

func TierNames() []string {
	names := make([]string, len(allTiers))
	for index, name := range allTiers {
		names[index] = string(name)
	}
	return names
}

func (row Row) InTier(name string) bool {
	return tier(name).matches(row)
}

func matchingTiers(row Row) []string {
	names := []string{}
	for _, candidate := range allTiers {
		if candidate.matches(row) {
			names = append(names, string(candidate))
		}
	}
	return names
}

func (settings boardSettings) agentsMayChange(row Row) bool {
	return slices.ContainsFunc(settings.AgentTiers, func(candidate tier) bool { return candidate.matches(row) })
}

func (candidate tier) matches(row Row) bool {
	pr := row.PullRequest
	mine := strings.EqualFold(pr.Author, row.Viewer)
	switch candidate {
	case tierMyDrafts:
		return mine && pr.IsDraft
	case tierMyAwaitingReview:
		return mine && !pr.IsDraft && pr.ReviewDecision == ReviewDecisionNone
	case tierMyReviewed:
		return mine && !pr.IsDraft && pr.ReviewDecision != ReviewDecisionNone
	case tierReviewRequested:
		return !mine && !pr.IsDraft && len(pr.RequestedUsers)+len(pr.RequestedTeams) > 0
	case tierOthers:
		return !mine && !pr.IsDraft
	case tierOthersDrafts:
		return !mine && pr.IsDraft
	}
	return false
}

func (settings boardSettings) tierName(row Row) string {
	for _, candidate := range settings.Order {
		if candidate.matches(row) {
			return string(candidate)
		}
	}
	return ""
}

func (settings boardSettings) section(row plugin.Row) int {
	pullRequestRow := row.(Row)
	position := slices.IndexFunc(settings.Order, func(candidate tier) bool { return candidate.matches(pullRequestRow) })
	if position < 0 {
		return len(settings.Order)
	}
	return position
}

func stackParents(rows []plugin.Row) []int {
	type branch struct{ repository, name string }
	owners := map[branch]int{}
	for index, row := range rows {
		pr := row.(Row).PullRequest
		if pr.HeadInAnotherRepository {
			continue
		}
		key := branch{pr.Repository.FullName(), pr.HeadBranch}
		if _, taken := owners[key]; !taken {
			owners[key] = index
		}
	}
	parentOf := make([]int, len(rows))
	for index, row := range rows {
		pr := row.(Row).PullRequest
		parentOf[index] = -1
		if parent, found := owners[branch{pr.Repository.FullName(), pr.BaseBranch}]; found && parent != index {
			parentOf[index] = parent
		}
	}
	return parentOf
}

func stackParentKeys(rows []plugin.Row) map[string]string {
	keys := map[string]string{}
	for index, parent := range stackParents(rows) {
		if parent >= 0 {
			keys[rows[index].Key()] = rows[parent].Key()
		}
	}
	return keys
}

func inStackOrder(newestFirst []plugin.Row) []plugin.Row {
	parentOf := stackParents(newestFirst)
	children := make([][]int, len(newestFirst))
	reached := make([]bool, len(newestFirst))
	var roots []int
	for index := range newestFirst {
		for current := index; !reached[current]; current = parentOf[current] {
			reached[current] = true
			if parentOf[current] < 0 {
				roots = append(roots, current)
				break
			}
			children[parentOf[current]] = append(children[parentOf[current]], current)
		}
	}
	ordered := make([]plugin.Row, 0, len(newestFirst))
	placed := make([]bool, len(newestFirst))
	var place func(index int)
	place = func(index int) {
		if placed[index] {
			return
		}
		placed[index] = true
		ordered = append(ordered, newestFirst[index])
		for _, child := range children[index] {
			place(child)
		}
	}
	for _, root := range roots {
		place(root)
	}
	for index := range newestFirst {
		place(index)
	}
	return ordered
}
