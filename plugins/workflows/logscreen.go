package workflows

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

const (
	contextLinesAboveStep  = 2
	contextLinesBelowError = 2
)

const logTabWidth = 4

type logLoadedMessage struct {
	screen   *logScreen
	sequence int
	job      Job
	lines    []LogLine
	noJobs   bool
	err      error
}

type logScreen struct {
	plugin.ScrollBody
	provider     Provider
	run          Run
	job          Job
	choosesJob   bool
	startingStep *Step
	selection    plugin.Selection
	loadsStarted int
	state        logState
	landed       bool
	logLines     []LogLine
	errorLines   []int
	jumpedTo     int
	drawnKinds   []LogLineKind
	lineStarts   []int
	search       logSearch
}

type logSearch struct {
	input   textinput.Model
	query   string
	matches []int
	current int
}

type logState int

const (
	logLoading logState = iota
	logFailed
	logNoJobs
	logLoaded
)

func newLogScreen(provider Provider, run Run, job Job, startingStep *Step, selection plugin.Selection) *logScreen {
	input := textinput.New()
	input.Prompt = "/"
	input.Cursor.SetMode(cursor.CursorStatic)
	return &logScreen{
		provider: provider, run: run, job: job, startingStep: startingStep, selection: selection, jumpedTo: -1,
		ScrollBody: plugin.ScrollBody{Width: 120, Height: 30}, search: logSearch{input: input, current: -1},
	}
}

func newLogScreenForRun(provider Provider, run Run, selection plugin.Selection) *logScreen {
	screen := newLogScreen(provider, run, Job{}, nil, selection)
	screen.choosesJob = true
	return screen
}

func jobToRead(jobs []Job) Job {
	if index := slices.IndexFunc(jobs, func(job Job) bool { return job.Status == RunStatusFailed }); index >= 0 {
		return jobs[index]
	}
	return jobs[0]
}

func (screen *logScreen) Init() tea.Cmd {
	return screen.load()
}

func (screen *logScreen) load() tea.Cmd {
	run, job, choosesJob := screen.run, screen.job, screen.choosesJob
	screen.loadsStarted++
	sequence := screen.loadsStarted
	return func() tea.Msg {
		message := logLoadedMessage{screen: screen, sequence: sequence, job: job}
		if choosesJob || !job.Status.finished() {
			jobs, err := screen.provider.Jobs(run)
			if err != nil {
				message.err = err
				return message
			}
			if choosesJob {
				if len(jobs) == 0 {
					message.noJobs = true
					return message
				}
				message.job = jobToRead(jobs)
			} else if index := slices.IndexFunc(jobs, func(listed Job) bool { return listed.ID == job.ID }); index >= 0 {
				message.job = jobs[index]
			}
			if !message.job.Status.finished() {
				return message
			}
		}
		message.lines, message.err = screen.provider.JobLog(run, message.job)
		return message
	}
}

func (screen *logScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	next, command := screen.update(message)
	screen.Clamp()
	return next, command
}

func (screen *logScreen) update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case logLoadedMessage:
		if message.screen != screen || message.sequence != screen.loadsStarted {
			return screen, nil
		}
		if message.err != nil {
			screen.state = logFailed
			return screen, screen.selection.Run(plugin.Effect{Notice: "Failed: " + ui.FirstLine(message.err)})
		}
		if message.noJobs {
			screen.state = logNoJobs
			return screen, nil
		}
		screen.state = logLoaded
		screen.job = message.job
		screen.choosesJob = false
		return screen, screen.show(message.lines)
	case tea.MouseMsg:
		return screen, screen.CopySelected(message, screen.selection)
	case tea.KeyMsg:
		return screen.handleKey(message)
	}
	return screen, nil
}

func (screen *logScreen) show(lines []LogLine) tea.Cmd {
	screen.logLines = lines
	screen.errorLines = nil
	for index, line := range lines {
		if line.Kind == LogLineError {
			screen.errorLines = append(screen.errorLines, index)
		}
	}
	screen.jumpedTo = -1
	screen.draw()
	screen.Mouse.Selection.Clear()
	screen.findMatches()
	if !screen.landed && len(lines) > 0 {
		screen.landed = true
		return screen.landOnStartingLine()
	}
	return nil
}

func (screen *logScreen) landOnStartingLine() tea.Cmd {
	step := screen.stepToStartAt()
	if step != nil {
		if line := screen.firstLineFrom(*step); line >= 0 {
			screen.Viewport.Offset = max(0, screen.lineStarts[line]-contextLinesAboveStep)
			return nil
		}
	}
	screen.landOnJob()
	if step != nil {
		return screen.selection.Run(plugin.Effect{Notice: step.Name + " has no log lines"})
	}
	return nil
}

func (screen *logScreen) landOnJob() {
	if len(screen.errorLines) > 0 {
		screen.revealError(screen.errorLines[0])
		return
	}
	screen.Viewport.Offset = max(0, screen.lineStarts[screen.failedStepLine()]-contextLinesAboveStep)
}

func (screen *logScreen) stepToStartAt() *Step {
	if screen.startingStep == nil {
		return nil
	}
	if index := slices.IndexFunc(screen.job.Steps, func(step Step) bool { return step.Name == screen.startingStep.Name }); index >= 0 {
		return &screen.job.Steps[index]
	}
	return screen.startingStep
}

func (screen *logScreen) firstLineFrom(step Step) int {
	if step.StartedAt.IsZero() {
		return -1
	}
	return slices.IndexFunc(screen.logLines, func(line LogLine) bool { return !line.Time.Before(step.StartedAt) })
}

func (screen *logScreen) failedStepLine() int {
	for _, step := range screen.job.Steps {
		if step.Status != RunStatusFailed {
			continue
		}
		if index := screen.firstLineFrom(step); index >= 0 {
			return index
		}
	}
	return 0
}

func (screen *logScreen) revealError(line int) {
	screen.jumpedTo = line
	screen.Viewport.Offset = max(0, screen.lineStarts[line]-(screen.Rows()-1-contextLinesBelowError))
}

func (screen *logScreen) draw() {
	screen.Lines = screen.Lines[:0]
	screen.drawnKinds = screen.drawnKinds[:0]
	screen.lineStarts = screen.lineStarts[:0]
	for _, line := range screen.logLines {
		screen.lineStarts = append(screen.lineStarts, len(screen.Lines))
		text := strings.ReplaceAll(line.Text, "\t", strings.Repeat(" ", logTabWidth))
		for _, wrapped := range strings.Split(ansi.Wrap(text, max(screen.Width, 1), ""), "\n") {
			screen.Lines = append(screen.Lines, wrapped)
			screen.drawnKinds = append(screen.drawnKinds, line.Kind)
		}
	}
}

func logLineStyle(kind LogLineKind) lipgloss.Style {
	switch kind {
	case LogLineGroup:
		return ui.BoldStyle
	case LogLineError:
		return ui.RedStyle
	case LogLineWarning:
		return ui.YellowStyle
	case LogLineCommand, LogLineDebug:
		return ui.DimStyle
	}
	return ui.PlainStyle
}

func (screen *logScreen) lineAtDrawnRow(row int) int {
	return max(0, sort.SearchInts(screen.lineStarts, row+1)-1)
}

func (screen *logScreen) handleKey(message tea.KeyMsg) (plugin.Screen, tea.Cmd) {
	screen.Mouse.Selection.Clear()
	if screen.Typing() {
		return screen, screen.handleSearchKey(message)
	}
	key := message.String()
	switch key {
	case "k":
		key = "up"
	case "j":
		key = "down"
	}
	if screen.Viewport.Scroll(key, len(screen.Lines), screen.Rows()) {
		return screen, nil
	}
	switch key {
	case "esc":
		if screen.search.query == "" {
			return nil, nil
		}
		screen.clearSearch()
	case "q":
		return nil, nil
	case "/":
		screen.search.input.SetValue(screen.search.query)
		screen.search.input.CursorEnd()
		return screen, screen.search.input.Focus()
	case "n":
		return screen, screen.jumpToMatch(1)
	case "N":
		return screen, screen.jumpToMatch(-1)
	case "e":
		return screen, screen.jumpToError(1)
	case "E":
		return screen, screen.jumpToError(-1)
	case "o":
		return screen, screen.selection.Run(openInBrowser(screen.urlToOpen()))
	case "r":
		screen.state = logLoading
		return screen, screen.load()
	}
	return screen, nil
}

func (screen *logScreen) handleSearchKey(message tea.KeyMsg) tea.Cmd {
	switch message.String() {
	case "esc":
		screen.search.input.Blur()
		screen.clearSearch()
		return nil
	case "enter":
		screen.search.input.Blur()
		screen.search.query = screen.search.input.Value()
		screen.findMatches()
		return screen.jumpToMatch(1)
	}
	var command tea.Cmd
	screen.search.input, command = screen.search.input.Update(message)
	return command
}

func (screen *logScreen) clearSearch() {
	screen.search.input.SetValue("")
	screen.search.query = ""
	screen.findMatches()
}

func (screen *logScreen) findMatches() {
	screen.search.matches = nil
	screen.search.current = -1
	if screen.search.query == "" {
		return
	}
	wanted := strings.ToLower(screen.search.query)
	for index, line := range screen.logLines {
		if strings.Contains(strings.ToLower(line.Text), wanted) {
			screen.search.matches = append(screen.search.matches, index)
		}
	}
}

func (screen *logScreen) jumpToMatch(direction int) tea.Cmd {
	if screen.search.query == "" {
		return nil
	}
	if len(screen.search.matches) == 0 {
		return screen.selection.Run(plugin.Effect{Notice: "No matches"})
	}
	count := len(screen.search.matches)
	position := (screen.search.current + direction + count) % count
	if screen.search.current < 0 {
		top := screen.lineAtDrawnRow(screen.Viewport.Offset)
		after := sort.SearchInts(screen.search.matches, top)
		position = after % count
		if direction < 0 {
			position = (after - 1 + count) % count
		}
	}
	screen.search.current = position
	screen.jumpedTo = -1
	screen.Viewport.Offset = max(0, screen.lineStarts[screen.search.matches[position]]-screen.Rows()/3)
	return nil
}

func (screen *logScreen) styledRow(row string, kind LogLineKind) string {
	style := logLineStyle(kind)
	if screen.search.query == "" {
		return style.Render(row)
	}
	lowered := strings.ToLower(row)
	if len(lowered) != len(row) {
		return style.Render(row)
	}
	wanted := strings.ToLower(screen.search.query)
	var styled strings.Builder
	for {
		index := strings.Index(lowered, wanted)
		if index < 0 {
			break
		}
		styled.WriteString(style.Render(row[:index]) + ui.SelectedStyle.Render(row[index:index+len(wanted)]))
		row, lowered = row[index+len(wanted):], lowered[index+len(wanted):]
	}
	return styled.String() + style.Render(row)
}

func (screen *logScreen) Typing() bool { return screen.search.input.Focused() }

func (screen *logScreen) urlToOpen() string {
	if screen.job.URL != "" {
		return screen.job.URL
	}
	return screen.run.URL
}

func (screen *logScreen) jumpToError(direction int) tea.Cmd {
	from := screen.referenceLine()
	index := -1
	for position, line := range screen.errorLines {
		if direction > 0 && line > from {
			index = position
			break
		}
		if direction < 0 && line < from {
			index = position
		}
	}
	if index < 0 {
		return screen.selection.Run(plugin.Effect{Notice: "No more errors"})
	}
	screen.revealError(screen.errorLines[index])
	return nil
}

func (screen *logScreen) referenceLine() int {
	if screen.jumpedTo >= 0 {
		start := screen.lineStarts[screen.jumpedTo]
		if start >= screen.Viewport.Offset && start < screen.Viewport.Offset+screen.Rows() {
			return screen.jumpedTo
		}
	}
	if len(screen.lineStarts) == 0 {
		return 0
	}
	return screen.lineAtDrawnRow(screen.Viewport.Offset)
}

func (screen *logScreen) Status() string {
	if screen.search.query != "" && len(screen.search.matches) == 0 {
		return "no matches"
	}
	if screen.search.current >= 0 {
		return fmt.Sprintf("match %d of %d", screen.search.current+1, len(screen.search.matches))
	}
	return screen.ScrollBody.Status()
}

func (screen *logScreen) Help() []string {
	if screen.Typing() {
		return []string{"enter", "search", "esc", "cancel"}
	}
	return []string{"↑/↓", "scroll", "pgup/pgdn", "page", "/", "search", "n/N", "match", "e/E", "error", "o", "open", "r", "reload"}
}

func (screen *logScreen) View(width, height int) string {
	screen.Height = height
	if width != screen.Width {
		top := screen.lineAtDrawnRow(screen.Viewport.Offset)
		screen.Width = width
		if len(screen.logLines) > 0 {
			screen.draw()
			screen.Viewport.Offset = screen.lineStarts[top]
		}
	}
	header := ui.BoldStyle.Render(screen.run.Repository.FullName())
	if screen.job.Name != "" {
		header = ui.BoldStyle.Render(screen.run.Repository.FullName()+"  "+screen.job.Name) + "  " + screen.job.Status.mark() + " " + screen.job.Status.name()
	}

	var body []string
	switch {
	case len(screen.logLines) > 0:
		visible := screen.Viewport.Visible(screen.Lines, screen.Rows())
		body = make([]string, len(visible))
		for index, row := range visible {
			body[index] = screen.styledRow(row, screen.drawnKinds[screen.Viewport.Offset+index])
		}
		body = screen.Mouse.Selection.Highlighted(body, screen.Viewport.Offset, width)
	case screen.state == logLoading:
		body = []string{ui.DimStyle.Render("Loading log…")}
	case screen.state == logFailed:
		body = []string{ui.DimStyle.Render("The log failed to load.")}
	case screen.state == logNoJobs:
		body = []string{ui.DimStyle.Render("This run has no jobs.")}
	case !screen.job.Status.finished():
		body = []string{ui.DimStyle.Render("Logs are available once " + screen.job.Name + " finishes.")}
	default:
		body = []string{ui.DimStyle.Render("This log is empty.")}
	}
	if screen.Typing() {
		screen.search.input.Width = max(width-ansi.StringWidth(screen.search.input.Prompt)-1, 1)
		for len(body) < screen.Rows() {
			body = append(body, "")
		}
		body[screen.Rows()-1] = screen.search.input.View()
	}
	return strings.Join(append([]string{header}, body...), "\n")
}
