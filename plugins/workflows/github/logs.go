package github

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/shell"
	"github.com/ghmeier/operator/plugins/workflows"
)

var logMarkers = []struct {
	prefix string
	kind   workflows.LogLineKind
}{
	{"##[group]", workflows.LogLineGroup},
	{"##[command]", workflows.LogLineCommand},
	{"##[error]", workflows.LogLineError},
	{"##[warning]", workflows.LogLineWarning},
	{"##[notice]", workflows.LogLineNotice},
	{"##[debug]", workflows.LogLineDebug},
}

const (
	endGroupMarker    = "##[endgroup]"
	bareCommandMarker = "[command]"
)

func (github *provider) JobLog(run workflows.Run, job workflows.Job) ([]workflows.LogLine, error) {
	endpoint := fmt.Sprintf("repos/%s/actions/jobs/%d/logs", run.Repository.FullName(), job.ID)
	// gh refuses to print a response that contains terminal escape sequences unless it is told to allow them.
	output, err := shell.Run("gh", "api", "--allow-escape-sequences", endpoint)
	if err != nil {
		return nil, err
	}
	return parseJobLog(string(output)), nil
}

func parseJobLog(log string) []workflows.LogLine {
	rawLines := strings.Split(strings.TrimPrefix(log, "\ufeff"), "\n")
	if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}
	lines := make([]workflows.LogLine, 0, len(rawLines))
	var logged time.Time
	for _, raw := range rawLines {
		text := strings.TrimSuffix(raw, "\r")
		if stamp, rest, found := strings.Cut(text, " "); found {
			if parsed, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
				logged, text = parsed, rest
			}
		}
		text = ansi.Strip(text)
		if strings.HasPrefix(text, endGroupMarker) {
			continue
		}
		line := workflows.LogLine{Time: logged, Text: text}
		if strings.HasPrefix(text, bareCommandMarker) {
			line.Kind, line.Text = workflows.LogLineCommand, strings.TrimPrefix(text, bareCommandMarker)
			lines = append(lines, line)
			continue
		}
		for _, marker := range logMarkers {
			if strings.HasPrefix(text, marker.prefix) {
				line.Kind, line.Text = marker.kind, strings.TrimPrefix(text, marker.prefix)
				break
			}
		}
		lines = append(lines, line)
	}
	return lines
}
