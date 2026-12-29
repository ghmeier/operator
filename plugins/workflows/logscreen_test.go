package workflows

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func logWithErrorsAt(lineCount int, errorLines ...int) []LogLine {
	lines := make([]LogLine, lineCount)
	for index := range lines {
		lines[index] = LogLine{Time: at(12, 2), Text: fmt.Sprintf("output %d", index)}
	}
	for number, index := range errorLines {
		lines[index] = LogLine{Time: at(12, 2), Kind: LogLineError, Text: fmt.Sprintf("failure %d", number)}
	}
	return lines
}

func openedLog(t *testing.T, provider *fakeProvider, jobIndex int) *plugin.Model {
	t.Helper()
	model := openedScreen(t, provider)
	for _, job := range provider.jobs[provider.runs[storefrontRepository][1].ID][:jobIndex] {
		for range len(job.Steps) + 1 {
			plugintest.Press(t, model, "j")
		}
	}
	plugintest.Press(t, model, "enter")
	return model
}

func TestEnterOnAFailedJobOpensItsLogOnTheFirstErrorLine(t *testing.T) {
	provider := newFakeProvider()
	failed := provider.jobs[provider.runs[storefrontRepository][1].ID][1]
	provider.jobLogs[failed.ID] = logWithErrorsAt(300, 120, 250)

	model := openedLog(t, provider, 1)

	assertShows(t, model, failed.Name, "output 100", "failure 0", "output 122")
	assertHides(t, model, "output 5", "output 125", "failure 1")
}

func TestErrorKeysMoveBetweenErrorLinesAndSayWhenThereAreNoMore(t *testing.T) {
	provider := newFakeProvider()
	failed := provider.jobs[provider.runs[storefrontRepository][1].ID][1]
	provider.jobLogs[failed.ID] = logWithErrorsAt(200, 20, 100, 190)
	model := openedLog(t, provider, 1)
	assertShows(t, model, "failure 0")

	plugintest.Press(t, model, "e")

	assertShows(t, model, "failure 1")
	assertHides(t, model, "failure 0")

	plugintest.Press(t, model, "e", "e")

	assertShows(t, model, "failure 2", "No more errors")

	plugintest.Press(t, model, "E", "E")

	assertShows(t, model, "failure 0")

	plugintest.Press(t, model, "E")

	assertShows(t, model, "failure 0", "No more errors")
}

func TestOpeningAnUnfinishedJobsLogSaysItIsNotAvailableYetWithoutFetchingIt(t *testing.T) {
	provider := newFakeProvider()
	running := provider.jobs[provider.runs[storefrontRepository][1].ID][0]
	provider.jobs[provider.runs[storefrontRepository][1].ID][0].Status = RunStatusRunning

	model := openedLog(t, provider, 0)

	assertShows(t, model, "Logs are available once "+running.Name+" finishes.")
	if len(provider.jobLogRequests) != 0 {
		t.Fatalf("the log of an unfinished job was requested: %v", provider.jobLogRequests)
	}
}

func logWithTexts(texts ...string) []LogLine {
	lines := make([]LogLine, len(texts))
	for index, text := range texts {
		lines[index] = LogLine{Time: at(12, 2), Text: text}
	}
	return lines
}

func TestSearchJumpsToTheFirstMatchBelowTheTopAndNextWrapsAround(t *testing.T) {
	provider := newFakeProvider()
	failed := provider.jobs[provider.runs[storefrontRepository][1].ID][1]
	lines := logWithErrorsAt(300, 280)
	for _, index := range []int{40, 120, 200} {
		lines[index].Text = fmt.Sprintf("Needle at %d", index)
	}
	provider.jobLogs[failed.ID] = lines
	model := openedLog(t, provider, 1)
	plugintest.Press(t, model, "home", "/")

	plugintest.Press(t, model, strings.Split("needle", "")...)

	assertShows(t, model, "/needle")

	plugintest.Press(t, model, "enter")

	assertShows(t, model, "Needle at 40", "match 1 of 3")

	plugintest.Press(t, model, "n", "n")

	assertShows(t, model, "Needle at 200", "match 3 of 3")

	plugintest.Press(t, model, "n")

	assertShows(t, model, "Needle at 40", "match 1 of 3")
}

func TestSearchWithoutAMatchSaysSoAndEscapeClearsTheQueryBeforeLeaving(t *testing.T) {
	provider := newFakeProvider()
	failed := provider.jobs[provider.runs[storefrontRepository][1].ID][1]
	provider.jobLogs[failed.ID] = logWithErrorsAt(50, 10)
	model := openedLog(t, provider, 1)

	plugintest.Press(t, model, "/")
	plugintest.Press(t, model, strings.Split("absent", "")...)
	plugintest.Press(t, model, "enter")

	assertShows(t, model, "No matches")

	plugintest.Press(t, model, "esc")

	assertShows(t, model, failed.Name)
	assertHides(t, model, "no matches")

	plugintest.Press(t, model, "esc")

	assertHides(t, model, "output 1")
}

func TestEnterOnAStepOpensTheLogWithTheStepsFirstLineNearTheTop(t *testing.T) {
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][1]
	provider.jobs[run.ID][0].Steps[1].StartedAt = at(12, 0).Add(150 * time.Second)
	lines := logWithErrorsAt(300)
	for index := range lines {
		lines[index].Time = at(12, 0).Add(time.Duration(index) * time.Second)
	}
	provider.jobLogs[provider.jobs[run.ID][0].ID] = lines
	model := openedScreen(t, provider)
	plugintest.Press(t, model, "j", "j")

	plugintest.Press(t, model, "enter")

	assertShows(t, model, "output 148", "output 150")
	assertHides(t, model, "output 147")
}

func TestLogKeyOnARunOpensTheLogOfItsFailedJobOnTheError(t *testing.T) {
	provider := newFakeProvider()
	failed := provider.jobs[provider.runs[storefrontRepository][1].ID][1]
	provider.jobLogs[failed.ID] = logWithErrorsAt(300, 120)
	model := startedModel(t, provider, "")

	plugintest.Press(t, model, "L")

	assertShows(t, model, failed.Name, "failure 0")
	assertHides(t, model, "output 5")
}

func TestALateAnswerForAClosedLogScreenDoesNotChangeTheOpenOne(t *testing.T) {
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][1]
	succeeded, failed := provider.jobs[run.ID][0], provider.jobs[run.ID][1]
	provider.jobLogs[succeeded.ID] = []LogLine{{Text: "compiled"}}
	closed := newLogScreen(provider, run, succeeded, nil, plugin.Selection{})
	lateAnswer := closed.Init()()
	open := newLogScreen(provider, run, failed, nil, plugin.Selection{})
	open.Init()

	open.Update(lateAnswer)

	if view := open.View(160, 40); strings.Contains(view, provider.jobLogs[succeeded.ID][0].Text) {
		t.Fatalf("view:\n%s", view)
	}
}
