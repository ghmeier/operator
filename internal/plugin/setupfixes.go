package plugin

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/shell"
)

func offerFixes(streams SetupStreams, checks []Check, results [][]Finding) (latest [][]Finding, interrupted bool) {
	var attempted []Finding
	for _, finding := range distinctFindings(results) {
		if finding.Severity == Passed || len(finding.FixCommands) == 0 {
			continue
		}
		fmt.Fprintln(streams.Output)
		question := fmt.Sprintf("%s Run %s now?", finding.Text, commandsInOrder(finding.FixCommands))
		accepted, interrupted := confirm(streams, question, false)
		if interrupted {
			return nil, true
		}
		if !accepted {
			continue
		}
		if runFix(streams, finding.FixCommands) {
			return nil, true
		}
		attempted = append(attempted, finding)
	}

	var again []Check
	var unchanged [][]Finding
	for index, checked := range results {
		if slices.ContainsFunc(checked, func(finding Finding) bool { return containsFinding(attempted, finding) }) {
			again = append(again, checks[index])
		} else {
			unchanged = append(unchanged, checked)
		}
	}
	if len(again) == 0 {
		return results, false
	}
	found := runChecks(again)
	fmt.Fprintln(streams.Output)
	writeFindings(streams.Output, distinctFindings(found))
	return append(unchanged, found...), false
}

func runFix(streams SetupStreams, commands [][]string) (interrupted bool) {
	for index, command := range commands {
		err := shell.RunAttached(streams.Input, streams.Output, streams.ErrorOutput, command...)
		if err == nil {
			continue
		}
		if errors.Is(err, shell.ErrInterrupted) {
			fmt.Fprintf(streams.Output, "Interrupted, but %s may have finished. To complete the fix by hand: %s\n", strings.Join(command, " "), commandsInOrder(commands[index:]))
			return true
		}
		fmt.Fprintf(streams.Output, "%s failed: %v\n", strings.Join(command, " "), err)
		if index > 0 {
			fmt.Fprintf(streams.Output, "Still to run by hand: %s\n", commandsInOrder(commands[index:]))
		}
		return false
	}
	return false
}

func commandsInOrder(commands [][]string) string {
	lines := make([]string, len(commands))
	for index, command := range commands {
		lines[index] = strings.Join(command, " ")
	}
	return strings.Join(lines, ", then: ")
}
