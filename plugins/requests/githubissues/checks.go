package githubissues

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"sync"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

func (provider *provider) Checks() []plugin.Check {
	return []plugin.Check{{Title: "[github_issues] sources", Run: provider.checkRepositories}}
}

func (provider *provider) checkRepositories() []plugin.Finding {
	var repositories []string
	for _, source := range provider.sources {
		if !slices.Contains(repositories, source.Repository) {
			repositories = append(repositories, source.Repository)
		}
	}
	findings := make([]plugin.Finding, len(repositories))
	var group sync.WaitGroup
	for index, repository := range repositories {
		group.Go(func() {
			findings[index] = checkRepository(repository)
		})
	}
	group.Wait()
	return findings
}

func checkRepository(repository string) plugin.Finding {
	_, err := shell.Run("gh", "issue", "list", "-R", repository, "--limit", "1", "--json", "number")
	switch {
	case err == nil:
		return plugin.Finding{Severity: plugin.Passed, Text: "[github_issues] sources: gh can read the issues of " + repository + "."}
	case errors.Is(err, exec.ErrNotFound):
		return plugin.Finding{
			Severity: plugin.Problem,
			Text:     "gh is not on the PATH, so no GitHub issues can load.",
			Fix:      "Install the GitHub command-line tool from https://cli.github.com, then run: gh auth login",
		}
	}
	return plugin.Finding{
		Severity: plugin.Problem,
		Text:     fmt.Sprintf("[github_issues] sources: gh cannot read the issues of %s: %v.", repository, err),
		Fix:      "Give each source a repository that has issues and that your gh login can read, or run: gh auth login",
	}
}
