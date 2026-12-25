package plugin

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ghmeier/operator/internal/shell"
)

func offerFixes(streams SetupStreams, checks []Check, results [][]Finding) (interrupted bool) {
	var attempted []Finding
	for _, finding := range distinctFindings(results) {
		if finding.Severity == Passed || len(finding.FixCommands) == 0 {
			continue
		}
		fmt.Fprintln(streams.Output)
		question := fmt.Sprintf("%s Run %s now?", finding.Text, commandsInOrder(finding.FixCommands))
		if !confirm(streams, question, false) {
			continue
		}
		if runFix(streams, finding.FixCommands) {
			return true
		}
		attempted = append(attempted, finding)
	}

	var rechecked []int
	var again []Check
	for index, checked := range results {
		if slices.ContainsFunc(checked, func(finding Finding) bool { return containsFinding(attempted, finding) }) {
			rechecked = append(rechecked, index)
			again = append(again, checks[index])
		}
	}
	if len(again) == 0 {
		return false
	}
	found := runChecks(again)
	for position, index := range rechecked {
		results[index] = found[position]
	}
	fmt.Fprintln(streams.Output)
	writeFindings(streams.Output, distinctFindings(found))
	return false
}

func runFix(streams SetupStreams, commands [][]string) (interrupted bool) {
	for index, command := range commands {
		err := shell.RunAttached(streams.Input, streams.Output, streams.ErrorOutput, command...)
		if err == nil {
			continue
		}
		interrupted = errors.Is(err, shell.ErrInterrupted)
		if !interrupted {
			fmt.Fprintf(streams.Output, "%s failed: %v\n", strings.Join(command, " "), err)
		}
		if index > 0 {
			fmt.Fprintf(streams.Output, "Still to run by hand: %s\n", commandsInOrder(commands[index:]))
		}
		return interrupted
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
