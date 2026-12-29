package agentplans

import (
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/images"
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

const (
	messageKey = "c"
	watchKey   = "C"
)

const (
	notesShownFrom = 100
	notesLimit     = 50
	notesRule      = "│ "
)

type documentLoadedMessage struct {
	key  string
	body string
	err  error
}

type notesLoadedMessage struct {
	key   string
	notes []Note
	err   error
}

type documentScreen struct {
	plugin.ScrollBody
	settings        settings
	row             Row
	selection       plugin.Selection
	body            string
	renderedWidth   int
	loading         bool
	notes           []Note
	notesError      error
	notesLoading    bool
	notesViewport   ui.Viewport
	drawnNotes      []string
	drawnNotesWidth int
}

func newDocumentScreen(settings settings, selection plugin.Selection) *documentScreen {
	return &documentScreen{
		settings: settings, row: selection.Row.(Row), selection: selection, ScrollBody: plugin.ScrollBody{Width: 120, Height: 30}, loading: true, notesLoading: true,
	}
}

func (screen *documentScreen) Init() tea.Cmd {
	row := screen.row
	loadDocument := func() tea.Msg {
		body, err := os.ReadFile(row.Path)
		return documentLoadedMessage{key: row.Key(), body: string(body), err: err}
	}
	loadNotes := func() tea.Msg {
		documentCheckout, _ := screen.settings.checkoutNamed(row.Repository)
		notes, err := documentCheckout.documents.Notes(documentCheckout.path, row.Doc.File, notesLimit)
		return notesLoadedMessage{key: row.Key(), notes: notes, err: err}
	}
	return tea.Batch(loadDocument, loadNotes)
}

func (screen *documentScreen) splitWidths() (documentWidth, notesWidth int) {
	if screen.Width < notesShownFrom {
		return screen.Width, 0
	}
	documentWidth = screen.Width * 2 / 3
	return documentWidth, screen.Width - documentWidth - lipgloss.Width(notesRule)
}

func (screen *documentScreen) show(body string) {
	screen.body = body
	documentWidth, _ := screen.splitWidths()
	screen.Lines = screen.settings.images.Render(withLocalImageAddresses(body, screen.row), documentWidth)
	if len(screen.Lines) == 0 {
		screen.Lines = []string{ui.DimStyle.Render("This document is empty.")}
	}
	screen.renderedWidth = documentWidth
	screen.Mouse.Selection.Clear()
}

func (screen *documentScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	next, command := screen.update(message)
	screen.Clamp()
	return next, command
}

func (screen *documentScreen) update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case documentLoadedMessage:
		if message.key != screen.row.Key() {
			return screen, nil
		}
		screen.loading = false
		if message.err != nil {
			screen.Lines = []string{ui.DimStyle.Render("This document failed to load.")}
			return screen, screen.selection.Run(plugin.Effect{Notice: "Failed: " + ui.FirstLine(message.err)})
		}
		screen.show(withoutFrontMatter(message.body))
		return screen, screen.settings.images.Load([]string{withLocalImageAddresses(screen.body, screen.row)}, readLocalImage)
	case images.LoadedMessage:
		if !screen.loading && screen.body != "" {
			screen.show(screen.body)
		}
	case notesLoadedMessage:
		if message.key == screen.row.Key() {
			screen.notes, screen.notesError, screen.notesLoading = message.notes, message.err, false
			screen.drawnNotes = nil
		}
	case tea.MouseMsg:
		return screen, screen.handleMouse(message)
	case tea.KeyMsg:
		return screen.handleKey(message.String())
	}
	return screen, nil
}

func (screen *documentScreen) handleMouse(event tea.MouseMsg) tea.Cmd {
	if documentWidth, notesWidth := screen.splitWidths(); notesWidth > 0 && event.X >= documentWidth {
		if scrolled := ui.WheelScroll(event); scrolled != 0 {
			screen.notesViewport.Offset += scrolled
			screen.notesViewport.Clamp(len(screen.noteLines(notesWidth)), screen.Rows())
			return nil
		}
		if event.Button == tea.MouseButtonLeft && event.Action == tea.MouseActionPress {
			return nil
		}
	}
	if screen.loading {
		screen.Mouse.HandleScrolled(event, &screen.Viewport, screen.Rows(), nil)
		return nil
	}
	return screen.CopySelected(event, screen.selection)
}

func (screen *documentScreen) handleKey(key string) (plugin.Screen, tea.Cmd) {
	screen.Mouse.Selection.Clear()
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
	case "esc", "q":
		return nil, nil
	case "v":
		return screen, screen.selection.Run(screen.settings.openInEditor(screen.row))
	case statusKey, messageKey, watchKey, changesKey:
		return screen, screen.selection.RunAction(key)
	}
	return screen, nil
}

func (screen *documentScreen) View(width, height int) string {
	screen.Width, screen.Height = width, height
	documentWidth, notesWidth := screen.splitWidths()
	if !screen.loading && screen.body != "" && screen.renderedWidth != documentWidth {
		screen.show(screen.body)
	}
	header := ui.BoldStyle.Render(screen.row.Repository+" "+screen.row.Doc.File) + "  " + screen.row.Doc.Title
	body := []string{ui.DimStyle.Render("Loading…")}
	if !screen.loading {
		body = screen.Viewport.Visible(screen.Lines, screen.Rows())
		body = screen.Mouse.Selection.Highlighted(body, screen.Viewport.Offset, documentWidth)
	}
	if notesWidth == 0 {
		return strings.Join(append([]string{header}, body...), "\n")
	}
	notes := screen.notesViewport.Visible(screen.noteLines(notesWidth), screen.Rows())
	rule := ui.DimStyle.Render(notesRule)
	lines := []string{header}
	for row := 0; row < screen.Rows(); row++ {
		lines = append(lines, ui.Fit(lineAt(body, row), documentWidth)+rule+lineAt(notes, row))
	}
	return strings.Join(lines, "\n")
}

func lineAt(lines []string, row int) string {
	if row < len(lines) {
		return lines[row]
	}
	return ""
}

func wrapped(text string, width int) []string {
	return strings.Split(ansi.Wrap(text, width, ""), "\n")
}

func (screen *documentScreen) noteLines(width int) []string {
	if screen.drawnNotes == nil || screen.drawnNotesWidth != width {
		screen.drawnNotes, screen.drawnNotesWidth = screen.drawNoteLines(width), width
	}
	return screen.drawnNotes
}

func (screen *documentScreen) drawNoteLines(width int) []string {
	lines := []string{ui.BoldStyle.Render("Notes")}
	switch {
	case screen.notesLoading:
		return append(lines, ui.DimStyle.Render("Loading…"))
	case screen.notesError != nil:
		for _, line := range wrapped("Notes failed to load: "+ui.FirstLine(screen.notesError), width) {
			lines = append(lines, ui.DimStyle.Render(line))
		}
		return lines
	case len(screen.notes) == 0:
		return append(lines, ui.DimStyle.Render("No notes yet."))
	}
	for _, note := range screen.notes {
		heading := note.Written.Local().Format("2006-01-02 15:04") + "  " + note.Author
		lines = append(lines, ui.DimStyle.Render(ansi.Truncate(heading, width, "…")))
		lines = append(lines, wrapped(note.Text, width)...)
		lines = append(lines, "")
	}
	return lines
}

func (screen *documentScreen) Help() []string {
	help := []string{"↑/↓", "scroll", "pgup/pgdn", "page", "v", screen.settings.editor.Name, statusKey, "status"}
	for _, key := range []string{messageKey, watchKey, changesKey} {
		if label, applies := screen.selection.ActionLabel(key); applies {
			help = append(help, key, label)
		}
	}
	return help
}
