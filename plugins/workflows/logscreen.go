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
	provider     Provider
	run          Run
	job          Job
	choosesJob   bool
	startingStep *Step
	selection    plugin.Selection
	loadsStarted int
	state        logState
	landed       bool
	lines        []LogLine
	errorLines   []int
	jumpedTo     int
	width        int
	height       int
	drawn        []string
	drawnKinds   []LogLineKind
	lineStarts   []int
	viewport     ui.Viewport
	mouse        ui.LineMouse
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
		width: 120, height: 30, search: logSearch{input: input, current: -1},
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

func (screen *logScreen) rows() int {
	return max(screen.height-1, 1)
}

func (screen *logScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	next, command := screen.update(message)
	screen.viewport.Clamp(len(screen.drawn), screen.rows())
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
		return screen, screen.handleMouse(message)
	case tea.KeyMsg:
		return screen.handleKey(message)
	}
	return screen, nil
}

func (screen *logScreen) show(lines []LogLine) tea.Cmd {
	screen.lines = lines
	screen.errorLines = nil
	for index, line := range lines {
		if line.Kind == LogLineError {
			screen.errorLines = append(screen.errorLines, index)
		}
	}
	screen.jumpedTo = -1
	screen.draw()
	screen.mouse.Selection.Clear()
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
			screen.viewport.Offset = max(0, screen.lineStarts[line]-contextLinesAboveStep)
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
	screen.viewport.Offset = max(0, screen.lineStarts[screen.failedStepLine()]-contextLinesAboveStep)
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
	return slices.IndexFunc(screen.lines, func(line LogLine) bool { return !line.Time.Before(step.StartedAt) })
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
	screen.viewport.Offset = max(0, screen.lineStarts[line]-(screen.rows()-1-contextLinesBelowError))
}

func (screen *logScreen) draw() {
	screen.drawn = screen.drawn[:0]
	screen.drawnKinds = screen.drawnKinds[:0]
	screen.lineStarts = screen.lineStarts[:0]
	for _, line := range screen.lines {
		screen.lineStarts = append(screen.lineStarts, len(screen.drawn))
		text := strings.ReplaceAll(line.Text, "\t", strings.Repeat(" ", logTabWidth))
		for _, wrapped := range strings.Split(ansi.Wrap(text, max(screen.width, 1), ""), "\n") {
			screen.drawn = append(screen.drawn, wrapped)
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

func (screen *logScreen) handleMouse(event tea.MouseMsg) tea.Cmd {
	if text, copied := screen.mouse.HandleScrolled(event, &screen.viewport, screen.rows(), screen.drawn); copied {
		return screen.selection.Run(plugin.Effect{Copy: text})
	}
	return nil
}

func (screen *logScreen) handleKey(message tea.KeyMsg) (plugin.Screen, tea.Cmd) {
	screen.mouse.Selection.Clear()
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
	if screen.viewport.Scroll(key, len(screen.drawn), screen.rows()) {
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
	for index, line := range screen.lines {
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
		top := screen.lineAtDrawnRow(screen.viewport.Offset)
		after := sort.SearchInts(screen.search.matches, top)
		position = after % count
		if direction < 0 {
			position = (after - 1 + count) % count
		}
	}
	screen.search.current = position
	screen.jumpedTo = -1
	screen.viewport.Offset = max(0, screen.lineStarts[screen.search.matches[position]]-screen.rows()/3)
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
		if start >= screen.viewport.Offset && start < screen.viewport.Offset+screen.rows() {
			return screen.jumpedTo
		}
	}
	if len(screen.lineStarts) == 0 {
		return 0
	}
	return screen.lineAtDrawnRow(screen.viewport.Offset)
}

func (screen *logScreen) Status() string {
	if screen.search.query != "" && len(screen.search.matches) == 0 {
		return "no matches"
	}
	if screen.search.current >= 0 {
		return fmt.Sprintf("match %d of %d", screen.search.current+1, len(screen.search.matches))
	}
	return screen.viewport.Position(len(screen.drawn), screen.rows())
}

func (screen *logScreen) Help() []string {
	if screen.Typing() {
		return []string{"enter", "search", "esc", "cancel"}
	}
	return []string{"↑/↓", "scroll", "pgup/pgdn", "page", "/", "search", "n/N", "match", "e/E", "error", "o", "open", "r", "reload"}
}

func (screen *logScreen) View(width, height int) string {
	screen.height = height
	if width != screen.width {
		top := screen.lineAtDrawnRow(screen.viewport.Offset)
		screen.width = width
		if len(screen.lines) > 0 {
			screen.draw()
			screen.viewport.Offset = screen.lineStarts[top]
		}
	}
	header := ui.BoldStyle.Render(screen.run.Repository.FullName())
	if screen.job.Name != "" {
		header = ui.BoldStyle.Render(screen.run.Repository.FullName()+"  "+screen.job.Name) + "  " + screen.job.Status.mark() + " " + screen.job.Status.name()
	}

	var body []string
	switch {
	case len(screen.lines) > 0:
		visible := screen.viewport.Visible(screen.drawn, screen.rows())
		body = make([]string, len(visible))
		for index, row := range visible {
			body[index] = screen.styledRow(row, screen.drawnKinds[screen.viewport.Offset+index])
		}
		body = screen.mouse.Selection.Highlighted(body, screen.viewport.Offset, width)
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
		for len(body) < screen.rows() {
			body = append(body, "")
		}
		body[screen.rows()-1] = screen.search.input.View()
	}
	return strings.Join(append([]string{header}, body...), "\n")
}
