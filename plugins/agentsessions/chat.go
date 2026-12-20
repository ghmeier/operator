package agentsessions

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
)

const (
	chatEditorKey = "ctrl+e"
	entryIndent   = "  "
	sending       = "sending…"
	delivered     = "sent"
)

type chatUpdatesMessage struct {
	feed    *chatFeed
	updates []ChatUpdate
	ended   bool
	err     error
}

type chatSentMessage struct {
	feed *chatFeed
	sent *chatEntry
	err  error
}

type chatFeed struct {
	stop    context.CancelFunc
	ctx     context.Context
	changed chan struct{}

	mutex   sync.Mutex
	waiting []ChatUpdate
	ended   bool
	err     error
}

func newChatFeed() *chatFeed {
	ctx, stop := context.WithCancel(context.Background())
	return &chatFeed{ctx: ctx, stop: stop, changed: make(chan struct{}, 1)}
}

func (feed *chatFeed) follow(chat chatProvider, session Session) tea.Msg {
	err := chat.Watch(feed.ctx, session, func(update ChatUpdate) {
		feed.change(func() { feed.waiting = append(feed.waiting, update) })
	})
	feed.change(func() { feed.ended, feed.err = true, err })
	return nil
}

func (feed *chatFeed) change(apply func()) {
	feed.mutex.Lock()
	apply()
	feed.mutex.Unlock()
	select {
	case feed.changed <- struct{}{}:
	default:
	}
}

func (feed *chatFeed) next() tea.Msg {
	<-feed.changed
	feed.mutex.Lock()
	defer feed.mutex.Unlock()
	message := chatUpdatesMessage{feed: feed, updates: feed.waiting, ended: feed.ended, err: feed.err}
	feed.waiting = nil
	return message
}

type chatEntry struct {
	message  ChatMessage
	delivery string
	lines    []string
	width    int
}

type chatScreen struct {
	chat      chatProvider
	send      func(text string) error
	session   Session
	selection plugin.Selection
	topic     topic
	input     textinput.Model
	feed      *chatFeed

	loaded  bool
	ended   bool
	failure error
	status  Status
	detail  string
	entries []*chatEntry

	width     int
	height    int
	lines     []string
	viewport  ui.Viewport
	mouse     ui.LineMouse
	following bool
}

func openChatScreen(provider Provider, selection plugin.Selection, session Session, about topic) plugin.Effect {
	send := func(text string) error { return provider.Send(session, text) }
	return plugin.Effect{Screen: newChatScreen(provider.(chatProvider), send, session, selection, about)}
}

func newChatScreen(chat chatProvider, send func(text string) error, session Session, selection plugin.Selection, about topic) *chatScreen {
	input := textinput.New()
	input.Prompt = "> "
	input.Placeholder = "Message " + session.Name
	input.Cursor.SetMode(cursor.CursorStatic)
	input.Focus()
	return &chatScreen{
		chat: chat, send: send, session: session, selection: selection, topic: about, input: input, feed: newChatFeed(),
		status: session.Status, width: 120, height: 30, following: true,
	}
}

func (screen *chatScreen) Init() tea.Cmd {
	return tea.Batch(func() tea.Msg { return screen.feed.follow(screen.chat, screen.session) }, screen.feed.next)
}

func (screen *chatScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case chatUpdatesMessage:
		if message.feed != screen.feed {
			return screen, nil
		}
		screen.apply(message)
		if message.ended {
			return screen, nil
		}
		return screen, screen.feed.next
	case chatSentMessage:
		if message.feed != screen.feed {
			return screen, nil
		}
		return screen, screen.finishSend(message)
	case tea.MouseMsg:
		text, copied := screen.mouse.HandleScrolled(message, &screen.viewport, screen.rows(), screen.lines)
		screen.noteScrolled()
		if copied {
			return screen, screen.selection.Run(plugin.Effect{Copy: text})
		}
	case tea.KeyMsg:
		return screen.handleKey(message)
	}
	return screen, nil
}

func (screen *chatScreen) apply(message chatUpdatesMessage) {
	screen.ended, screen.failure = message.ended, message.err
	for _, update := range message.updates {
		screen.loaded = true
		if update.Status != "" {
			screen.status, screen.detail = update.Status, update.Detail
		}
		if update.Message == nil {
			continue
		}
		if update.Message.FromPerson {
			screen.forgetSent(update.Message.Text)
		}
		screen.entries = append(screen.entries, &chatEntry{message: *update.Message})
	}
}

func (screen *chatScreen) forgetSent(shown string) {
	index := slices.IndexFunc(screen.entries, func(entry *chatEntry) bool {
		return entry.delivery != "" && strings.HasPrefix(strings.TrimSpace(shown), entry.message.Text)
	})
	if index >= 0 {
		screen.entries = slices.Delete(screen.entries, index, index+1)
	}
}

func (screen *chatScreen) handleKey(message tea.KeyMsg) (plugin.Screen, tea.Cmd) {
	screen.mouse.Selection.Clear()
	key := message.String()
	switch key {
	case "up", "down", "pgup", "pgdown":
		screen.viewport.Scroll(key, len(screen.lines), screen.rows())
		screen.noteScrolled()
		return screen, nil
	case chatEditorKey:
		return screen, screen.writeInEditor()
	}
	if !screen.Typing() {
		switch key {
		case "enter":
			screen.input.Focus()
		case "esc", "q":
			screen.feed.stop()
			return nil, nil
		}
		return screen, nil
	}
	switch key {
	case "esc":
		if screen.input.Value() == "" {
			screen.feed.stop()
			return nil, nil
		}
		screen.input.Blur()
		return screen, nil
	case "enter":
		text := strings.TrimSpace(screen.input.Value())
		if text == "" {
			return screen, nil
		}
		screen.input.SetValue("")
		return screen, screen.say(screen.tagged(text))
	}
	var command tea.Cmd
	screen.input, command = screen.input.Update(message)
	return screen, command
}

func (screen *chatScreen) tagged(text string) string {
	if screen.topic.tag == "" || strings.HasPrefix(text, screen.topic.tag) {
		return text
	}
	return screen.topic.tag + " " + text
}

func (screen *chatScreen) say(text string) tea.Cmd {
	sent := &chatEntry{message: ChatMessage{FromPerson: true, Text: text}, delivery: sending}
	screen.entries = append(screen.entries, sent)
	screen.following = true
	feed, send := screen.feed, screen.send
	return func() tea.Msg { return chatSentMessage{feed: feed, sent: sent, err: send(text)} }
}

func (screen *chatScreen) finishSend(message chatSentMessage) tea.Cmd {
	if message.err == nil {
		message.sent.delivery, message.sent.lines = delivered, nil
		screen.topic.tag = ""
		return nil
	}
	screen.entries = slices.DeleteFunc(screen.entries, func(entry *chatEntry) bool { return entry == message.sent })
	if screen.input.Value() == "" {
		screen.input.SetValue(message.sent.message.Text)
		screen.input.CursorEnd()
	}
	return screen.selection.Run(plugin.Effect{Notice: "Not sent: " + ui.FirstLine(message.err)})
}

func (screen *chatScreen) writeInEditor() tea.Cmd {
	opening := screen.topic.opening
	if typed := screen.input.Value(); typed != "" {
		opening += "\n\n" + typed
	}
	return screen.selection.Run(editMessage(screen.selection, opening, func(text string) tea.Cmd {
		screen.input.SetValue("")
		return screen.say(text)
	}))
}

func (screen *chatScreen) rows() int { return max(screen.height-2, 1) }

func (screen *chatScreen) noteScrolled() {
	screen.viewport.Clamp(len(screen.lines), screen.rows())
	screen.following = screen.viewport.Offset >= len(screen.lines)-screen.rows()
}

func (screen *chatScreen) View(width, height int) string {
	if screen.width != width {
		screen.mouse.Selection.Clear()
	}
	screen.width, screen.height = width, height
	screen.input.Width = max(width-ansi.StringWidth(screen.input.Prompt)-1, 1)
	screen.lines = screen.draw()
	if screen.following {
		screen.viewport.Offset = len(screen.lines)
	}
	body := screen.viewport.Visible(screen.lines, screen.rows())
	body = screen.mouse.Selection.Highlighted(body, screen.viewport.Offset, width)
	for len(body) < screen.rows() {
		body = append(body, "")
	}
	header := ansi.Truncate(ui.BoldStyle.Render(ui.Printable(screen.session.Name))+"  "+ui.DimStyle.Render(ui.Printable(screen.standing())), width, "…")
	return strings.Join(append(append([]string{header}, body...), screen.input.View()), "\n")
}

func (screen *chatScreen) standing() string {
	switch {
	case screen.ended:
		reason := "the conversation ended"
		if screen.failure != nil {
			reason = ui.FirstLine(screen.failure)
		}
		return "Not live: " + reason
	case !screen.loaded:
		return "Loading…"
	case screen.status == StatusBusy && screen.detail != "":
		return "working: " + ui.FirstLineOfText(screen.detail)
	case screen.status == StatusBusy:
		return "working…"
	case screen.status == StatusBlocked:
		return "waiting for you"
	}
	return ""
}

func (screen *chatScreen) draw() []string {
	var lines []string
	for _, entry := range screen.entries {
		if entry.lines == nil || entry.width != screen.width {
			entry.lines, entry.width = screen.drawEntry(entry), screen.width
		}
		lines = append(append(lines, entry.lines...), "")
	}
	if len(lines) == 0 {
		if !screen.loaded && !screen.ended {
			return []string{ui.DimStyle.Render("Loading…")}
		}
		return []string{ui.DimStyle.Render("No messages yet.")}
	}
	return lines[:len(lines)-1]
}

func (screen *chatScreen) drawEntry(entry *chatEntry) []string {
	message, style := entry.message, ui.BoldStyle
	speaker := cmp.Or(message.Sender, screen.session.Name)
	if message.FromPerson {
		speaker = "You"
	}
	heading := ui.Printable(speaker)
	if !message.At.IsZero() {
		heading += " · " + message.At.Local().Format("Jan 2 15:04")
	}
	if entry.delivery != "" {
		heading, style = heading+" · "+entry.delivery, ui.DimStyle
	}
	lines := []string{style.Render(ansi.Truncate(heading, screen.width, "…"))}
	if message.FromPerson {
		return append(lines, screen.wrapped(message.Text)...)
	}
	return append(lines, ui.RenderMarkdown(message.Text, screen.width)...)
}

func (screen *chatScreen) wrapped(text string) []string {
	lines := strings.Split(ansi.Wrap(ui.Printable(text), max(screen.width-len(entryIndent), 1), ""), "\n")
	for index, line := range lines {
		lines[index] = entryIndent + line
	}
	return lines
}

func (screen *chatScreen) Typing() bool { return screen.input.Focused() }

func (screen *chatScreen) Status() string {
	return screen.viewport.Position(len(screen.lines), screen.rows())
}

func (screen *chatScreen) Help() []string {
	enter := "send"
	if !screen.Typing() {
		enter = "type"
	}
	help := []string{"enter", enter, chatEditorKey, "editor", "↑/↓", "scroll"}
	if screen.Typing() && screen.input.Value() != "" {
		help = append(help, "esc", "stop typing")
	}
	return help
}
