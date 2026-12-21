// Package engine runs the flight simulation in its own goroutine. That
// goroutine is the simulation's only owner: commands reach it over a channel,
// and its state leaves it only as read-only snapshots, both as the latest
// snapshot and through channel-based subscriptions.
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"flightsim/internal/flight"
)

// Limits on the tick rate, in ticks per second.
const (
	MinTickRate = 10
	MaxTickRate = 60
)

const (
	// commandQueueSize bounds how many submitted commands can wait for the engine.
	commandQueueSize = 16
	// SubmitTimeout bounds how long Submit waits for room in a full command queue.
	SubmitTimeout = time.Second
)

var (
	// ErrBusy means the command queue stayed full for SubmitTimeout.
	ErrBusy = errors.New("engine busy: command queue full")
	// ErrStopped means the engine is no longer running.
	ErrStopped = errors.New("engine stopped")
)

// Config configures an Engine.
type Config struct {
	TickRate    int // ticks per second, within [MinTickRate, MaxTickRate]
	Start       flight.Aircraft
	Environment flight.Environment // the zero value is still air
	Logger      *slog.Logger
}

// Engine advances the simulation on every tick and applies submitted commands.
// Run must be called exactly once; the other methods are safe for concurrent use.
type Engine struct {
	tickInterval time.Duration
	log          *slog.Logger

	commands            chan submission
	subscribeRequests   chan subscribeRequest
	unsubscribeRequests chan chan Snapshot
	latest              atomic.Pointer[Snapshot]
	done                chan struct{} // closed when Run returns

	// Owned by the Run goroutine once it starts.
	sim         *flight.Simulation
	commandID   uint64 // ID of the most recently accepted command; 0 before the first
	ticks       uint64
	lastTick    time.Time
	subscribers map[chan Snapshot]struct{}
}

// submission is a command waiting to be accepted, with the channel its ID is returned on.
type submission struct {
	command flight.Command
	reply   chan uint64 // buffered, so the engine never blocks on a submitter that gave up
}

// New returns an engine holding the aircraft in cfg.Start, ready to Run.
// Its initial snapshot is available immediately.
func New(cfg Config) (*Engine, error) {
	if cfg.TickRate < MinTickRate || cfg.TickRate > MaxTickRate {
		return nil, fmt.Errorf("tick rate %d Hz is outside [%d, %d]", cfg.TickRate, MinTickRate, MaxTickRate)
	}
	e := &Engine{
		tickInterval:        time.Second / time.Duration(cfg.TickRate),
		log:                 cfg.Logger,
		commands:            make(chan submission, commandQueueSize),
		subscribeRequests:   make(chan subscribeRequest),
		unsubscribeRequests: make(chan chan Snapshot),
		done:                make(chan struct{}),
		sim:                 flight.NewSimulation(cfg.Start, cfg.Environment),
		lastTick:            time.Now(),
		subscribers:         make(map[chan Snapshot]struct{}),
	}
	e.publish(e.lastTick)
	return e, nil
}

// Run advances the simulation every tick, accepts commands and serves
// subscriptions until ctx is cancelled. When it returns, commands still queued
// are never applied and every subscription has been closed.
func (e *Engine) Run(ctx context.Context) {
	defer close(e.done)
	defer e.closeAllSubscriptions()

	ticker := time.NewTicker(e.tickInterval)
	defer ticker.Stop()

	// Starting is reported by the caller's "ready" log; stopping is reported here.
	defer func() { e.log.Info("engine stopped", "ticks", e.ticks) }() // read ticks at exit, not now

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			e.tick(now)
		case s := <-e.commands:
			e.accept(s)
		case r := <-e.subscribeRequests:
			e.addSubscriber(r)
		case updates := <-e.unsubscribeRequests:
			e.removeSubscriber(updates)
		}
	}
}

// Done is closed once Run has returned.
func (e *Engine) Done() <-chan struct{} {
	return e.done
}

// Latest returns the most recently published snapshot. It never blocks.
func (e *Engine) Latest() Snapshot {
	return *e.latest.Load()
}

// Snapshot is a read-only copy of the simulation state at one moment.
type Snapshot struct {
	Aircraft  flight.Aircraft
	Command   *CommandStatus // nil before the first command; never modified once published
	Timestamp time.Time      // when this snapshot was taken

	LastTick         time.Time // when the simulation last advanced (engine creation before the first tick)
	Ticks            uint64
	CommandsAccepted uint64
}

// CommandStatus is the most recently accepted command and its progress.
type CommandStatus struct {
	ID       uint64
	Progress flight.Progress
}

// Submit hands cmd to the engine and returns the ID it was accepted under.
// Once accepted, cmd is the active command, replacing any previous one, and
// the snapshot published before Submit returns already shows it.
//
// It returns ErrBusy if the command queue stays full for SubmitTimeout,
// ErrStopped if the engine stops first, or ctx's error if ctx ends first. If
// ctx ends after the command was queued, the command may still be applied.
func (e *Engine) Submit(ctx context.Context, cmd flight.Command) (uint64, error) {
	s := submission{command: cmd, reply: make(chan uint64, 1)}
	if err := e.enqueue(ctx, s); err != nil {
		return 0, err
	}
	return e.awaitAcceptance(ctx, s.reply)
}

func (e *Engine) enqueue(ctx context.Context, s submission) error {
	timeout := time.NewTimer(SubmitTimeout)
	defer timeout.Stop()

	select {
	case e.commands <- s:
		return nil
	case <-timeout.C:
		return ErrBusy
	case <-e.done:
		return ErrStopped
	case <-ctx.Done():
		return ctx.Err()
	}
}

// awaitAcceptance waits for a queued command's ID. It deliberately has no
// timeout: a running engine replies once it has handled the commands queued
// ahead of it, and a timeout here could report failure for a command that is
// about to be applied.
func (e *Engine) awaitAcceptance(ctx context.Context, reply <-chan uint64) (uint64, error) {
	select {
	case id := <-reply:
		return id, nil
	case <-e.done:
		// The engine replies before it stops, so a command accepted just
		// before the stop has its ID waiting here.
		select {
		case id := <-reply:
			return id, nil
		default:
			return 0, ErrStopped
		}
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

// tick advances the simulation by one fixed step.
func (e *Engine) tick(now time.Time) {
	event := e.sim.Step(e.tickInterval)
	e.ticks++
	e.lastTick = now

	switch event {
	case flight.WaypointReached:
		progress, _ := e.sim.Progress()
		e.log.Debug("waypoint reached", "command_id", e.commandID, "next_waypoint_index", progress.WaypointIndex)
	case flight.CommandCompleted:
		e.log.Info("command completed", "command_id", e.commandID)
	}

	e.publish(time.Now())
}

// accept makes a submitted command the active one, publishes the result, and
// only then replies, so the submitter's next read of the state shows it.
func (e *Engine) accept(s submission) {
	previous, hadPrevious := e.sim.Progress()
	replacedID := e.commandID

	e.sim.Start(s.command)
	e.commandID++

	progress, _ := e.sim.Progress()
	attrs := []any{
		"command_id", e.commandID,
		"type", progress.Kind,
		"waypoints", progress.WaypointCount,
		"loop", progress.Loop,
	}
	if hadPrevious && !previous.Completed {
		attrs = append(attrs, "replaced_command_id", replacedID)
	}
	e.log.Info("command accepted", attrs...)

	e.publish(time.Now())
	s.reply <- e.commandID
}

// publish makes the current state the latest snapshot and delivers it to every subscriber.
func (e *Engine) publish(now time.Time) {
	snap := Snapshot{
		Aircraft:         e.sim.Aircraft(),
		Timestamp:        now,
		LastTick:         e.lastTick,
		Ticks:            e.ticks,
		CommandsAccepted: e.commandID, // IDs count up from 1, so the latest is also the count
	}
	if progress, ok := e.sim.Progress(); ok {
		snap.Command = &CommandStatus{ID: e.commandID, Progress: progress}
	}
	e.latest.Store(&snap)
	for updates := range e.subscribers {
		deliverLatest(updates, snap)
	}
}
