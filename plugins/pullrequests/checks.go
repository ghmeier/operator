package pullrequests

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/plugin"
)

func (board *pullRequestBoard) Checks() []plugin.Check {
	return []plugin.Check{
		{Title: cloneRootSetting, Run: board.checkClones},
		{Title: "wt", Run: checkWorktrunk},
	}
}

func (board *pullRequestBoard) checkClones() []plugin.Finding {
	var unlisted []Repository
	for _, repository := range board.provider.Repositories() {
		deliberatelyNotCloned := slices.ContainsFunc(board.notCloned, func(name string) bool { return strings.EqualFold(name, repository.FullName()) })
		if !deliberatelyNotCloned && board.checkouts.Listed(repository.FullName()) == "" {
			unlisted = append(unlisted, repository)
		}
	}
	if len(unlisted) == 0 {
		return nil
	}
	cloneRoot := board.settings.CloneRoot
	if info, err := os.Stat(cloneRoot); err != nil || !info.IsDir() {
		return []plugin.Finding{{
			Severity: plugin.Warning,
			Text:     fmt.Sprintf("%s %q is not a directory, so the v key and whole-file views cannot use clones.", cloneRootSetting, cloneRoot),
			Fix:      "List the clones' directories in repositories at the top of the file, or set " + cloneRootSetting + " to the directory that holds them, each in a directory named after its repository.",
		}}
	}
	var missing []string
	for _, repository := range unlisted {
		clone := board.checkoutOf(repository)
		if info, err := os.Stat(clone); err != nil || !info.IsDir() {
			missing = append(missing, cmp.Or(clone, repository.FullName()+" (no clone)"))
		}
	}
	if len(missing) > 0 {
		return []plugin.Finding{{
			Severity: plugin.Warning,
			Text:     "The clones of some repositories are missing, so the v key and whole-file views cannot use them: " + strings.Join(missing, ", ") + ".",
			Fix:      "Clone each repository to the path shown, or list the directory of its clone in repositories at the top of the file.",
		}}
	}
	covered := "every repository"
	if len(unlisted) < len(board.provider.Repositories()) {
		covered = "every repository it is used for"
	}
	return []plugin.Finding{{Severity: plugin.Passed, Text: fmt.Sprintf("%s %q has a clone of %s.", cloneRootSetting, cloneRoot, covered)}}
}

func checkWorktrunk() []plugin.Finding {
	return []plugin.Finding{plugin.ProgramFinding("wt", plugin.Finding{
		Severity: plugin.Warning,
		Text:     "wt is not on the PATH, so the v key cannot check out a branch.",
		Fix:      "Install worktrunk from https://worktrunk.dev.",
	})}
}
