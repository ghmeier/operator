package github

import (
	"reflect"
	"testing"
	"time"

	"github.com/ghmeier/operator/plugins/workflows"
)

const jobLogResponse = "\ufeff2026-12-12T23:19:36.5048219Z Current runner version: '2.338.2'\n" +
	"2026-12-12T23:19:36.5071046Z ##[group]Runner Image Provisioner\n" +
	"2026-12-12T23:19:36.5072129Z Hosted Compute Agent\n" +
	"2026-12-12T23:19:36.5077258Z ##[endgroup]\n" +
	"2026-12-12T23:19:37.1000000Z ##[command]go test ./...\n" +
	"2026-12-12T23:19:37.2000000Z \x1b[36;1mcolored\x1b[0m output\n" +
	"2026-12-12T23:19:37.3000000Z [command]/usr/bin/git version\n" +
	"a continuation without a timestamp\n" +
	"2026-12-12T23:19:38.0000000Z ##[warning]Cache missed\n" +
	"2026-12-12T23:19:38.5000000Z ##[notice]Using fallback\n" +
	"2026-12-12T23:19:39.0000000Z ##[debug]Evaluating condition\n" +
	"2026-12-12T23:19:40.0000000Z ##[error]Process completed with exit code 1.\n"

func logTime(second int, fraction int) time.Time {
	return time.Date(2026, 12, 12, 23, 19, second, fraction, time.UTC)
}

func TestJobLogAsksForTheJobsLogAndParsesItsLines(t *testing.T) {
	stub := stubShell(t, jobLogResponse)
	job := workflows.Job{ID: 42}

	lines, err := newProvider(nil).JobLog(workflows.Run{Repository: storefront}, job)

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{"gh", "api", "--allow-escape-sequences", "repos/acme/storefront/actions/jobs/42/logs"})
	expected := []workflows.LogLine{
		{Time: logTime(36, 504821900), Kind: workflows.LogLinePlain, Text: "Current runner version: '2.338.2'"},
		{Time: logTime(36, 507104600), Kind: workflows.LogLineGroup, Text: "Runner Image Provisioner"},
		{Time: logTime(36, 507212900), Kind: workflows.LogLinePlain, Text: "Hosted Compute Agent"},
		{Time: logTime(37, 100000000), Kind: workflows.LogLineCommand, Text: "go test ./..."},
		{Time: logTime(37, 200000000), Kind: workflows.LogLinePlain, Text: "colored output"},
		{Time: logTime(37, 300000000), Kind: workflows.LogLineCommand, Text: "/usr/bin/git version"},
		{Time: logTime(37, 300000000), Kind: workflows.LogLinePlain, Text: "a continuation without a timestamp"},
		{Time: logTime(38, 0), Kind: workflows.LogLineWarning, Text: "Cache missed"},
		{Time: logTime(38, 500000000), Kind: workflows.LogLineNotice, Text: "Using fallback"},
		{Time: logTime(39, 0), Kind: workflows.LogLineDebug, Text: "Evaluating condition"},
		{Time: logTime(40, 0), Kind: workflows.LogLineError, Text: "Process completed with exit code 1."},
	}
	if !reflect.DeepEqual(lines, expected) {
		t.Fatalf("lines = %+v, expected %+v", lines, expected)
	}
}
