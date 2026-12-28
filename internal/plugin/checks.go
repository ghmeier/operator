package plugin

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/ghmeier/operator/internal/config"
	"github.com/ghmeier/operator/internal/shell"
)

type Check struct {
	Title string
	Run   func() []Finding
}

type Severity int

const (
	Passed Severity = iota
	Suggestion
	Warning
	Problem
)

type Finding struct {
	Severity    Severity
	Text        string
	Fix         string
	FixCommands [][]string
}

type Checker interface {
	Checks() []Check
}

type Advising interface {
	Advice() []Finding
}

type AdviceSources struct {
	sources []func() []Finding
}

func (advice *AdviceSources) Register(source func() []Finding) {
	advice.sources = append(advice.sources, source)
}

func (advice *AdviceSources) Advice() []Finding {
	var findings []Finding
	for _, source := range advice.sources {
		findings = append(findings, source()...)
	}
	return findings
}

func ProgramFinding(program string, missing Finding) Finding {
	if _, err := shell.LookPath(program); err != nil {
		return missing
	}
	return Finding{Severity: Passed, Text: program + " is on the PATH."}
}

type Described interface{ Description() Description }

type Description struct {
	Adds              string
	Needs             string
	ReadsRepositories bool
	UsesToolServer    bool
	Example           bool
}

var checkTimeLimit = 15 * time.Second

var listen = net.Listen

const recommendedMCPAddress = "127.0.0.1:7341"

func (host *Host) AddCheck(check Check) {
	host.checks = append(host.checks, check)
}

func (host *Host) AddChecksOf(value any) {
	if checker, isChecker := value.(Checker); isChecker {
		for _, check := range checker.Checks() {
			host.AddCheck(check)
		}
	}
	if using, isUsing := value.(UsingPrograms); isUsing {
		for _, program := range using.SetupPrograms() {
			host.setupPrograms = append(host.setupPrograms, pendingSetupProgram{plugin: host.current, program: program})
		}
	}
}

func (host *Host) addOwnChecks() {
	editor := host.file.Editor
	host.AddCheck(Check{Title: "[editor] command", Run: func() []Finding {
		return []Finding{ExecutableFinding("[editor] command", editor.Command[0])}
	}})
	if len(editor.TextCommand) > 0 {
		host.AddCheck(Check{Title: "[editor] text_command", Run: func() []Finding {
			return []Finding{ExecutableFinding("[editor] text_command", editor.TextCommand[0])}
		}})
	}
	if check, listsDirectories := host.directoriesCheck(); listsDirectories {
		host.AddCheck(check)
	}
	address := host.file.MCP.Address
	host.AddCheck(Check{Title: "[mcp] address", Run: func() []Finding { return mcpAddressFindings(address) }})
}

func ExecutableFinding(setting, executable string) Finding {
	if _, err := shell.LookPath(executable); err != nil {
		return Finding{
			Severity: Warning,
			Text:     fmt.Sprintf("%s runs %q, which is not on the PATH.", setting, executable),
			Fix:      fmt.Sprintf("Install %s, or set %s to a program that is installed.", executable, setting),
		}
	}
	return Finding{Severity: Passed, Text: fmt.Sprintf("%s runs %q, which is on the PATH.", setting, executable)}
}

func mcpAddressFindings(address string) []Finding {
	if address == "" {
		return []Finding{{
			Severity: Suggestion,
			Text:     "[mcp] address is not set, so agents cannot read the boards.",
			Fix:      fmt.Sprintf("Set [mcp] address = %q, then run opr --setup again, which offers to connect your agents if agent_sessions is on.", recommendedMCPAddress),
		}}
	}
	listener, err := listen("tcp", address)
	if err != nil {
		return []Finding{{
			Severity: Warning,
			Text:     fmt.Sprintf("[mcp] address %q cannot be listened on: %v. A running opr may hold it.", address, err),
			Fix:      "Quit the other opr, or set [mcp] address to a port that is free.",
		}}
	}
	listener.Close()
	return []Finding{{Severity: Passed, Text: fmt.Sprintf("[mcp] address %q is free to serve on.", address)}}
}

func (host *Host) adviceChecks() []Check {
	var checks []Check
	for _, available := range host.available {
		if advising, isAdvising := available.(Advising); isAdvising && !host.Enabled(available.Name()) {
			checks = append(checks, Check{Title: "suggestions for " + available.Name(), Run: advising.Advice})
		}
	}
	return checks
}

func runChecks(checks []Check) [][]Finding {
	results := make([]chan []Finding, len(checks))
	for index, check := range checks {
		results[index] = make(chan []Finding, 1)
		go func() { results[index] <- check.Run() }()
	}
	expired := make(chan struct{})
	timer := time.AfterFunc(checkTimeLimit, func() { close(expired) })
	defer timer.Stop()

	found := make([][]Finding, len(checks))
	for index, check := range checks {
		checked, finished := awaitFindings(results[index], expired)
		if !finished {
			checked = []Finding{{
				Severity: Warning,
				Text:     fmt.Sprintf("The check %q did not finish within %s.", check.Title, checkTimeLimit),
				Fix:      "Run opr --setup again; if it keeps timing out, check the network and the tools the check uses.",
			}}
		}
		found[index] = checked
	}
	return found
}

func distinctFindings(results [][]Finding) []Finding {
	var findings []Finding
	for _, checked := range results {
		for _, finding := range checked {
			if !containsFinding(findings, finding) {
				findings = append(findings, finding)
			}
		}
	}
	return findings
}

func containsFinding(findings []Finding, wanted Finding) bool {
	return slices.ContainsFunc(findings, func(finding Finding) bool { return reflect.DeepEqual(finding, wanted) })
}

func awaitFindings(result <-chan []Finding, expired <-chan struct{}) ([]Finding, bool) {
	select {
	case findings := <-result:
		return findings, true
	case <-expired:
	}
	select {
	case findings := <-result:
		return findings, true
	default:
		return nil, false
	}
}

const referenceLine = "Every setting, with comments: opr --reference"

func WriteSetup(streams SetupStreams, path string, available []Plugin) (problems, interrupted bool) {
	out := streams.Output
	asked := false
	if streams.Questions != nil {
		if opened, openErr := openConfiguration(path); openErr == nil {
			ends, failed, err := askSetupQuestions(streams, opened, available)
			switch {
			case errors.Is(err, ErrSetupInterrupted):
				return false, true
			case err != nil:
				writeFindings(out, problemFindings(err))
				return true, false
			case ends:
				return failed, false
			}
			asked = true
		}
	}

	var err error
	if !asked {
		var created bool
		created, err = writeStarterIfMissing(path)
		note := ""
		if created {
			note = " (written from the starter just now; edit it, then run opr --setup again)"
		}
		writeConfigurationPath(out, path, note)
	}

	var host *Host
	if err == nil {
		var file *config.File
		if file, err = config.Load(path); err == nil {
			host, err = NewHost(path, file, available)
		}
	}
	if err != nil {
		writeFindings(out, problemFindings(err))
		problems = true
	} else {
		if host.setUpPrograms(streams) {
			return false, true
		}
		if problems, interrupted = host.writeReport(streams, !asked); interrupted {
			return false, true
		}
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, referenceLine)
	return problems, false
}

func writeConfigurationPath(out io.Writer, path, note string) {
	fmt.Fprintf(out, "Configuration: %s%s\n\n", path, note)
}

func problemFindings(err error) []Finding {
	messages := []string{err.Error()}
	var setup setupError
	if errors.As(err, &setup) {
		commandLine, configuration := setup.messages()
		messages = commandLine
		for _, message := range configuration {
			messages = append(messages, setup.path+": "+message)
		}
	}
	findings := make([]Finding, len(messages))
	for index, message := range messages {
		findings[index] = Finding{Severity: Problem, Text: message}
	}
	return findings
}

func writeStarterIfMissing(path string) (created bool, err error) {
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if target, err := os.Readlink(path); err == nil {
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		return false, fmt.Errorf("%s is a link to %s, which does not exist; create that file, or remove the link", path, target)
	}
	if err := config.WriteStarter(path); err != nil {
		return false, err
	}
	return true, nil
}

func writeFindings(out io.Writer, findings []Finding) {
	headings := []struct {
		severity Severity
		title    string
	}{{Problem, "Problems"}, {Warning, "Warnings"}, {Suggestion, "Suggestions"}, {Passed, "Passed"}}
	for _, heading := range headings {
		wrote := false
		for _, finding := range findings {
			if finding.Severity != heading.severity {
				continue
			}
			if !wrote {
				fmt.Fprintln(out, heading.title)
				wrote = true
			}
			fmt.Fprintln(out, "  "+finding.Text)
			fix := finding.Fix
			if fix == "" && len(finding.FixCommands) > 0 {
				fix = "Run: " + commandsInOrder(finding.FixCommands)
			}
			if fix != "" {
				fmt.Fprintln(out, "    Fix: "+fix)
			}
		}
	}
}

func hasProblem(findings []Finding) bool {
	return slices.ContainsFunc(findings, func(finding Finding) bool { return finding.Severity == Problem })
}

func (host *Host) writeReport(streams SetupStreams, suggestsPlugins bool) (problems, interrupted bool) {
	checks := slices.Clone(host.checks)
	if suggestsPlugins {
		checks = append(checks, host.adviceChecks()...)
	}
	results := runChecks(checks)
	writeFindings(streams.Output, distinctFindings(results))
	if suggestsPlugins {
		host.writePluginsThatAreOff(streams.Output)
	}
	if streams.Questions != nil {
		results, interrupted = offerFixes(streams, checks, results)
	}
	return slices.ContainsFunc(results, hasProblem), interrupted
}

func (host *Host) writePluginsThatAreOff(out io.Writer) {
	var lines []string
	for _, available := range host.available {
		if host.Enabled(available.Name()) {
			continue
		}
		described, ok := available.(Described)
		if !ok {
			lines = append(lines, "  "+available.Name())
			continue
		}
		description := described.Description()
		lines = append(lines, fmt.Sprintf("  %s: %s; needs %s.", available.Name(), description.Adds, cmp.Or(description.Needs, "nothing more")))
	}
	if len(lines) > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, "Plugins that are off")
		fmt.Fprintln(out, strings.Join(lines, "\n"))
	}
}
