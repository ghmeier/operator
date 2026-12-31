package operator

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/ui"
	"github.com/ghmeier/operator/plugins/agentsessions"
)

const (
	eventTurn         = "operator_turn"
	eventFailed       = "operator_failed"
	eventPaused       = "operator_paused"
	eventTodo         = "operator_todo"
	eventTodoResolved = "operator_todo_resolved"
	eventTodoDone     = "operator_todo_done"
	eventMessage      = "operator_message"
)

var settleDelay = 30 * time.Second

const settleCeiling = 2 * time.Minute

const capWindow = time.Hour

const keptTurns = 200

const maxQueuedEvents = 200

var turnTimeLimit = 10 * time.Minute

func (loop *turnLoop) isInteresting(event plugin.Event) bool {
	if event.Board == pluginName && event.Kind != eventTodoDone {
		return false
	}
	if event.Kind == agentsessions.EventSessionMessage || event.Kind == agentsessions.EventSessionStarted {
		return false
	}
	return !slices.ContainsFunc(loop.ignoredEvents, func(ignored ignoredEvent) bool { return ignored.matches(event) })
}

type turnLoop struct {
	provider        Provider
	maxTurnsPerHour int
	publish         func(events ...plugin.Event)
	now             func() time.Time
	wait            func(time.Duration) <-chan time.Time
	settle          time.Duration
	settleCeiling   time.Duration
	ignoredEvents   []ignoredEvent
	inScope         func(event plugin.Event) bool
	openTodos       func() []todo
	recaller        recaller
	started         sync.Once
	quit            context.Context
	cancelQuit      context.CancelFunc

	mutex          sync.Mutex
	queued         []plugin.Event
	droppedEvents  int
	version        int
	receivedEvents int
	messages       []plugin.Event
	takenAt        time.Time
	paused         bool
	working        bool
	turnReturned   chan struct{}
	pausedSince    time.Time
	finished       []turn
	turnSequence   int
	wake           chan struct{}
	urgent         chan struct{}

	turnStarts     []time.Time
	pauseAnnounced bool
}

func newTurnLoop(provider Provider, maxTurnsPerHour int, ignoredEvents []ignoredEvent, publish func(events ...plugin.Event)) *turnLoop {
	quit, cancelQuit := context.WithCancel(context.Background())
	loop := &turnLoop{
		quit: quit, cancelQuit: cancelQuit,
		provider: provider, maxTurnsPerHour: maxTurnsPerHour, ignoredEvents: ignoredEvents, publish: publish,
		now: time.Now, wait: time.After, settle: settleDelay, settleCeiling: settleCeiling,
		wake: make(chan struct{}, 1), urgent: make(chan struct{}, 1),
	}
	loop.recaller.waiting = loop.waiting
	return loop
}

func (loop *turnLoop) waiting() []plugin.Event {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return slices.Concat(loop.queued, loop.messages)
}

func (loop *turnLoop) receive(events []plugin.Event) bool {
	var interesting []plugin.Event
	for _, event := range events {
		if loop.isInteresting(event) && (loop.inScope == nil || loop.inScope(event)) {
			interesting = append(interesting, event)
		}
	}
	if len(interesting) == 0 {
		return false
	}
	loop.mutex.Lock()
	loop.queued = append(loop.queued, interesting...)
	if excess := len(loop.queued) - maxQueuedEvents; excess > 0 {
		loop.queued = withoutLeastNeeded(loop.queued, excess)
		loop.droppedEvents += excess
	}
	startingEvents := countNotRoutine(interesting)
	loop.receivedEvents += startingEvents
	loop.mutex.Unlock()
	if startingEvents == 0 {
		return false
	}
	loop.signal(loop.wake)
	return true
}

func countNotRoutine(events []plugin.Event) int {
	count := 0
	for _, event := range events {
		if !event.Routine {
			count++
		}
	}
	return count
}

func withoutLeastNeeded(events []plugin.Event, excess int) []plugin.Event {
	routineToDrop := excess
	kept := slices.DeleteFunc(events, func(event plugin.Event) bool {
		if !event.Routine || routineToDrop == 0 {
			return false
		}
		routineToDrop--
		return true
	})
	return slices.Clone(kept[routineToDrop:])
}

func (loop *turnLoop) sendMessage(text string) {
	text = strings.ToValidUTF8(text, "\uFFFD")
	loop.mutex.Lock()
	message := plugin.Event{Board: pluginName, Kind: eventMessage, Actor: agentsessions.ActorPerson, Summary: ui.FirstLineOfText(text), Detail: text, Time: loop.now()}
	loop.publish(message)
	loop.messages = append(loop.messages, message)
	loop.version++
	loop.mutex.Unlock()
	loop.signal(loop.urgent)
	loop.signal(loop.wake)
}

func textsOf(messages []plugin.Event) []string {
	texts := make([]string, len(messages))
	for index, message := range messages {
		texts[index] = message.Detail
	}
	return texts
}

func (loop *turnLoop) togglePause() bool {
	loop.mutex.Lock()
	loop.paused = !loop.paused
	loop.pausedSince = loop.now()
	loop.version++
	paused := loop.paused
	loop.mutex.Unlock()
	if !paused {
		loop.signal(loop.wake)
	}
	return paused
}

var shutdownGrace = 5 * time.Second

func (loop *turnLoop) shutdown() {
	loop.cancelQuit()
	loop.mutex.Lock()
	returned := loop.turnReturned
	loop.mutex.Unlock()
	if returned == nil {
		return
	}
	select {
	case <-returned:
	case <-time.After(shutdownGrace):
	}
}

func (loop *turnLoop) currentVersion() int {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return loop.version
}

func (loop *turnLoop) hasWork() bool {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return loop.working || loop.readyToWorkLocked()
}

func (loop *turnLoop) readyToWorkLocked() bool {
	return !loop.paused && (countNotRoutine(loop.queued) > 0 || len(loop.messages) > 0)
}

func (loop *turnLoop) pauseState() (paused bool, since time.Time) {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return loop.paused, loop.pausedSince
}

type conversation struct {
	turns   []turn
	queued  []string
	working bool
	paused  bool
	version int
}

func (loop *turnLoop) conversation() conversation {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return conversation{
		turns: slices.Clone(loop.finished), queued: textsOf(loop.messages),
		working: loop.working, paused: loop.paused, version: loop.version,
	}
}

func (loop *turnLoop) signal(channel chan struct{}) {
	loop.started.Do(func() { go loop.run() })
	select {
	case channel <- struct{}{}:
	default:
	}
}

func (loop *turnLoop) take() (events, messages []plugin.Event, droppedEvents int) {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	events, messages, droppedEvents = loop.queued, loop.messages, loop.droppedEvents
	loop.queued, loop.messages, loop.droppedEvents = nil, nil, 0
	loop.takenAt = loop.now()
	loop.working = true
	loop.turnReturned = make(chan struct{})
	loop.version++
	return events, messages, droppedEvents
}

func (loop *turnLoop) eventCount() int {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return loop.receivedEvents
}

func (loop *turnLoop) hasMessages() bool {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return len(loop.messages) > 0
}

func (loop *turnLoop) isPaused() bool {
	paused, _ := loop.pauseState()
	return paused
}

func (loop *turnLoop) run() {
	for loop.awaitWork() {
		if loop.readyToStart() {
			loop.runTurn(loop.take())
		}
	}
}

func (loop *turnLoop) awaitWork() bool {
	for {
		if loop.quit.Err() != nil {
			return false
		}
		loop.mutex.Lock()
		ready := loop.readyToWorkLocked()
		loop.mutex.Unlock()
		if ready {
			return true
		}
		select {
		case <-loop.wake:
		case <-loop.quit.Done():
			return false
		}
	}
}

func (loop *turnLoop) readyToStart() bool {
	if !loop.hasMessages() && !loop.awaitQuiet() {
		return false
	}
	if loop.isPaused() {
		return false
	}
	return loop.hasMessages() || loop.awaitWindow()
}

func (loop *turnLoop) awaitQuiet() bool {
	deadline := loop.now().Add(loop.settleCeiling)
	elapsed := loop.wait(loop.settle)
	seenEvents := loop.eventCount()
	for {
		select {
		case <-elapsed:
			return true
		case <-loop.quit.Done():
			return false
		case <-loop.urgent:
			if loop.hasMessages() {
				return true
			}
		case <-loop.wake:
			count := loop.eventCount()
			if count == seenEvents {
				continue
			}
			seenEvents = count
			remaining := deadline.Sub(loop.now())
			if remaining <= 0 {
				return true
			}
			elapsed = loop.wait(min(loop.settle, remaining))
		}
	}
}

func (loop *turnLoop) sleep(duration time.Duration) bool {
	elapsed := loop.wait(duration)
	for {
		select {
		case <-elapsed:
			return true
		case <-loop.quit.Done():
			return false
		case <-loop.urgent:
			if loop.hasMessages() {
				return true
			}
		}
	}
}

func (loop *turnLoop) awaitWindow() bool {
	for {
		remaining := loop.untilTurnAllowed()
		if remaining <= 0 {
			return true
		}
		if !loop.pauseAnnounced {
			loop.pauseAnnounced = true
			resumes := loop.now().Add(remaining).Local().Format("15:04:05")
			loop.publish(plugin.Event{
				Board: pluginName, Kind: eventPaused,
				Summary: fmt.Sprintf("paused after %d turns in an hour; the next turn may run at %s", loop.maxTurnsPerHour, resumes),
			})
		}
		if !loop.sleep(remaining) || loop.isPaused() {
			return false
		}
		if loop.hasMessages() {
			return true
		}
	}
}

func (loop *turnLoop) untilTurnAllowed() time.Duration {
	now := loop.now()
	for len(loop.turnStarts) > 0 && now.Sub(loop.turnStarts[0]) >= capWindow {
		loop.turnStarts = loop.turnStarts[1:]
	}
	if len(loop.turnStarts) < loop.maxTurnsPerHour {
		return 0
	}
	return loop.turnStarts[len(loop.turnStarts)-loop.maxTurnsPerHour].Add(capWindow).Sub(now)
}

func (loop *turnLoop) runTurn(events, messages []plugin.Event, droppedEvents int) {
	now := loop.now()
	loop.turnStarts = append(loop.turnStarts, now)
	loop.pauseAnnounced = false
	defer loop.endTurn()
	ctx, cancel := context.WithTimeout(loop.quit, turnTimeLimit)
	defer cancel()
	prompt, unfinished := loop.prompt(ctx, now, events, messages, droppedEvents)
	texts := append(unfinished, textsOf(messages)...)
	finished := turn{started: now, messages: texts}
	reply, err := loop.provider.Wake(ctx, prompt)
	data := turnData(events, texts, reply, loop.now().Sub(now), err)
	if err != nil {
		if loop.quit.Err() != nil {
			loop.abandonTurn()
			return
		}
		message := strings.TrimSpace(err.Error())
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			message = "the turn did not finish within " + describeLimit(turnTimeLimit)
		}
		finished.failure = message
		loop.finish(finished, plugin.Event{Kind: eventFailed, Summary: "turn failed: " + ui.FirstLineOfText(message), Detail: message, Data: data})
		return
	}
	text := strings.TrimSpace(reply.Text)
	finished.reply, finished.toolUses = text, reply.ToolUses
	loop.finish(finished, plugin.Event{Kind: eventTurn, Summary: finished.summary(), Detail: text, Data: data})
}

func (loop *turnLoop) prompt(ctx context.Context, now time.Time, events, messages []plugin.Event, droppedEvents int) (string, []string) {
	var open []todo
	if loop.openTodos != nil {
		open = loop.openTodos()
	}
	loop.mutex.Lock()
	takenAt := loop.takenAt
	loop.mutex.Unlock()
	known := loop.recaller.recall(ctx, takenAt, events, messages, loop.finishedEvents())
	var prompt string
	if loop.recaller.search == nil {
		prompt = promptFor(now, events, textsOf(messages), droppedEvents, open, known.liveSessionIDs())
	} else {
		prompt = freshPromptFor(now, events, textsOf(messages), droppedEvents, open, known)
	}
	if known.rowsTimedOut {
		prompt = strings.TrimSuffix(prompt, lookCloser) + unknownStateNote + lookCloser
	}
	return prompt, textsOf(known.unfinishedEvents())
}

func (loop *turnLoop) finish(finished turn, event plugin.Event) {
	event.Board, event.Time = pluginName, loop.now()
	if len(finished.messages) > 0 {
		event.Actor = agentsessions.ActorPerson
	}
	finished.event = event
	loop.record(finished)
	loop.publish(event)
}

func (loop *turnLoop) finishedEvents() []plugin.Event {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	events := make([]plugin.Event, len(loop.finished))
	for index, finished := range loop.finished {
		events[index] = finished.event
	}
	return events
}

func (loop *turnLoop) endTurn() {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	close(loop.turnReturned)
}

func (loop *turnLoop) record(finished turn) {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	loop.working = false
	loop.version++
	loop.turnSequence++
	finished.sequence = loop.turnSequence
	kept := append([]turn{finished}, loop.finished...)
	loop.finished = kept[:min(len(kept), keptTurns)]
}

func (loop *turnLoop) abandonTurn() {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	loop.working = false
	loop.version++
}

func describeLimit(limit time.Duration) string {
	if limit%time.Minute == 0 {
		minutes := int(limit / time.Minute)
		if minutes == 1 {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", minutes)
	}
	return limit.String()
}
