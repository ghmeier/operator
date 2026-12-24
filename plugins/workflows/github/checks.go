package github

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/workflows"
)

func init() {
	workflows.RegisterAdvice(suggestWorkflows)
}

func (github *provider) Checks() []plugin.Check {
	return []plugin.Check{{Title: "Workflow repositories", Run: github.checkRepositories}}
}

func (github *provider) checkRepositories() []plugin.Finding {
	failures := make([]error, len(github.repositories))
	var group sync.WaitGroup
	for index, repository := range github.repositories {
		group.Go(func() {
			_, failures[index] = shell.Run("gh", "api", "repos/"+repository.FullName(), "--jq", ".full_name")
		})
	}
	group.Wait()

	var findings []plugin.Finding
	var readable []string
	for index, repository := range github.repositories {
		switch {
		case failures[index] == nil:
			readable = append(readable, repository.FullName())
		case errors.Is(failures[index], exec.ErrNotFound):
			return []plugin.Finding{{
				Severity: plugin.Problem,
				Text:     "gh is not on the PATH, so no workflow runs can load.",
				Fix:      "Install the GitHub command-line tool from https://cli.github.com, then run: gh auth login",
			}}
		default:
			findings = append(findings, plugin.Finding{
				Severity: plugin.Problem,
				Text:     fmt.Sprintf("Workflow repositories: gh cannot read %s: %v.", repository.FullName(), failures[index]),
				Fix:      "List only repositories that your gh login can read, each written as \"owner/name\", in repositories at the top of the file, in [workflows] repositories where that is set, or in a section's own, or run: gh auth login",
			})
		}
	}
	if len(readable) > 0 {
		findings = append(findings, plugin.Finding{Severity: plugin.Passed, Text: "Workflow repositories: gh can read " + strings.Join(readable, ", ") + "."})
	}
	return findings
}

func suggestWorkflows() []plugin.Finding {
	login, err := shell.Run("gh", "api", "user", "--jq", ".login")
	if err != nil {
		return nil
	}
	return []plugin.Finding{{
		Severity: plugin.Suggestion,
		Text:     fmt.Sprintf("gh is signed in as %s, so the workflows plugin could show GitHub Actions runs.", strings.TrimSpace(string(login))),
		Fix:      "Add \"workflows\" to plugins, with the repositories whose runs to show, each written as \"owner/name\", in repositories at the top of the file, or in [workflows] repositories to show a different list.",
	}}
}
