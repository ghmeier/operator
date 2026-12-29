package agentplans

import (
	"errors"
	"strings"

	"github.com/ghmeier/operator/internal/shell"
)

var (
	errCommitsNotInCheckout = errors.New("its commits are not in this checkout")
	errStartUnknown         = errors.New("git no longer knows where this branch started")
	errNoDefaultBranch      = errors.New("git does not say which branch is the default one")
)

func git(directory string, arguments ...string) (string, error) {
	output, err := shell.RunIn(directory, append([]string{"git"}, arguments...)...)
	return strings.TrimSpace(string(output)), err
}

func gitSucceeds(directory string, arguments ...string) bool {
	_, err := git(directory, arguments...)
	return err == nil
}

func nonEmptyLines(text string) []string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func defaultBranchOf(directory string) (string, error) {
	if named, err := git(directory, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if branch, found := strings.CutPrefix(named, "origin/"); found && branch != "" {
			return branch, nil
		}
	}
	for _, candidate := range []string{"main", "master"} {
		if gitSucceeds(directory, "rev-parse", "--verify", "--quiet", "refs/heads/"+candidate) {
			return candidate, nil
		}
	}
	return "", errNoDefaultBranch
}

func readBranchDiff(directory, branch, commit string) (text, endCommit string, err error) {
	start, end, err := branchRange(directory, branch, commit)
	if err != nil {
		return "", "", err
	}
	output, err := shell.RunIn(directory, "git", "-c", "diff.noprefix=false", "-c", "diff.mnemonicPrefix=false",
		"diff", "--no-color", "--no-ext-diff", start, end, "--")
	return string(output), end, err
}

func branchRange(directory, branch, commit string) (start, end string, err error) {
	defaultBranch, err := defaultBranchOf(directory)
	if err != nil {
		return "", "", err
	}
	end = branchEnd(directory, branch, commit)
	if end == "" {
		return "", "", errCommitsNotInCheckout
	}
	var defaults []string
	for _, ref := range []string{"refs/heads/" + defaultBranch, "refs/remotes/origin/" + defaultBranch} {
		if gitSucceeds(directory, "rev-parse", "--verify", "--quiet", ref) {
			defaults = append(defaults, ref)
		}
	}
	if len(defaults) == 0 {
		return "", "", errNoDefaultBranch
	}

	if !isContainedIn(directory, end, defaults...) {
		start, err = git(directory, append([]string{"merge-base", end}, defaults...)...)
		if err != nil || start == "" {
			return "", "", errStartUnknown
		}
		return start, end, nil
	}
	if start, fastForwardEnd, found := fastForwardRange(directory, defaultBranch, branch); found {
		return start, fastForwardEnd, nil
	}
	for _, ref := range defaults {
		if start, found := mergeCommitStart(directory, end, ref); found {
			return start, end, nil
		}
	}
	return "", "", errStartUnknown
}

func branchEnd(directory, branch, commit string) string {
	if resolved, err := git(directory, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch+"^{commit}"); err == nil && resolved != "" {
		return resolved
	}
	if commit == "" {
		return ""
	}
	resolved, err := git(directory, "rev-parse", "--verify", "--quiet", commit+"^{commit}")
	if err != nil {
		return ""
	}
	return resolved
}

func isContainedIn(directory, commit string, refs ...string) bool {
	arguments := append([]string{"rev-list", "--count", commit, "--not"}, refs...)
	count, err := git(directory, arguments...)
	return err == nil && count == "0"
}

func fastForwardRange(directory, defaultBranch, branch string) (start, end string, found bool) {
	output, err := git(directory, "reflog", "show", "--format=%H%x00%gs", "refs/heads/"+defaultBranch, "--")
	if err != nil {
		return "", "", false
	}
	entries := nonEmptyLines(output)
	for index, entry := range entries {
		commit, subject, _ := strings.Cut(entry, "\x00")
		if subject != "merge "+branch+": Fast-forward" {
			continue
		}
		if index+1 == len(entries) {
			return "", "", false
		}
		before, _, _ := strings.Cut(entries[index+1], "\x00")
		return before, commit, true
	}
	return "", "", false
}

func mergeCommitStart(directory, end, defaultRef string) (string, bool) {
	output, err := git(directory, "rev-list", "--merges", "--first-parent", "--ancestry-path", "--reverse", end+".."+defaultRef)
	merges := nonEmptyLines(output)
	if err != nil || len(merges) == 0 {
		return "", false
	}
	firstParent := merges[0] + "^1"
	if isContainedIn(directory, end, firstParent) {
		return "", false
	}
	start, err := git(directory, "merge-base", firstParent, end)
	return start, err == nil && start != ""
}
