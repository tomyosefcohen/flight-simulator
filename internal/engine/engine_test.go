package engine_test

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"flightsim/internal/engine"
	"flightsim/internal/flight"
)

// Tests run inside synctest bubbles: time is virtual, so a one-second wait
// is instant and deterministic, and synctest.Wait returns once every
// goroutine in the bubble is blocked, e.g. once the engine has handled a tick.

const tickRate = 20 // ticks per second: one tick every 50 ms

var start = flight.Aircraft{Position: flight.Position{Lat: 0, Lon: 0, Alt: 1000}}

func TestNewRejectsTickRatesOutsideTheAllowedRange(t *testing.T) {
	for _, rate := range []int{0, 9, 61, -20} {
		if _, err := engine.New(config(rate)); err == nil {
			t.Errorf("New with tick rate %d: expected an error", rate)
		}
	}
	for _, rate := range []int{10, 60} {
		if _, err := engine.New(config(rate)); err != nil {
			t.Errorf("New with tick rate %d: %v", rate, err)
		}
	}
}

func TestInitialSnapshotIsAvailableBeforeRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		created := time.Now()
		e := newEngine(t)

		snap := e.Latest()
		if snap.Aircraft != start || snap.Command != nil || snap.Ticks != 0 || snap.CommandsAccepted != 0 {
			t.Errorf("initial snapshot = %+v, want the start state with no command and zero counters", snap)
		}
		if !snap.Timestamp.Equal(created) || !snap.LastTick.Equal(created) {
			t.Errorf("initial times = %v, %v; want creation time %v", snap.Timestamp, snap.LastTick, created)
		}
	})
}

func TestEngineTicksAtTheConfiguredRate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		defer run(e)()

		time.Sleep(time.Second)
		synctest.Wait()

		snap := e.Latest()
		if snap.Ticks != tickRate {
			t.Errorf("ticks after one second = %d, want %d", snap.Ticks, tickRate)
		}
		if !snap.LastTick.Equal(time.Now()) || !snap.Timestamp.Equal(time.Now()) {
			t.Errorf("last tick at %v, snapshot at %v; want both at %v", snap.LastTick, snap.Timestamp, time.Now())
		}
		if snap.Aircraft != start {
			t.Errorf("idle aircraft moved to %+v", snap.Aircraft)
		}
	})
}

func TestAcceptedCommandIsInTheLatestSnapshotWhenSubmitReturns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		defer run(e)()
		target := waypoint(t, 0, 1, 1000)

		id, err := e.Submit(context.Background(), flight.NewGoTo(target))
		if err != nil {
			t.Fatal(err)
		}

		snap := e.Latest()
		if id != 1 || snap.Command == nil || snap.Command.ID != 1 {
			t.Fatalf("Submit returned %d; latest command = %+v; want ID 1 in both", id, snap.Command)
		}
		if p := snap.Command.Progress; p.Kind != flight.GoTo || p.Target != target || p.Completed {
			t.Errorf("progress = %+v, want an active go-to of %+v", p, target)
		}
		if snap.CommandsAccepted != 1 {
			t.Errorf("commands accepted = %d, want 1", snap.CommandsAccepted)
		}
	})
}

func TestCommandIsFlownOnTicksUntilCompleted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		defer run(e)()
		target := waypoint(t, 0.009, 0, 1000) // about 1 km north: 10 s at 100 m/s

		if _, err := e.Submit(context.Background(), flight.NewGoTo(target)); err != nil {
			t.Fatal(err)
		}

		time.Sleep(5 * time.Second)
		synctest.Wait()
		midway := e.Latest()
		if midway.Command.Progress.Completed || midway.Aircraft.GroundSpeed != flight.DefaultSpeed {
			t.Fatalf("after 5 s: %+v, want flying at default speed", midway)
		}

		time.Sleep(6 * time.Second)
		synctest.Wait()
		done := e.Latest()
		if !done.Command.Progress.Completed || done.Aircraft.Position != target.Position {
			t.Errorf("after 11 s: %+v, want completed at %+v", done, target.Position)
		}
	})
}

func TestEngineFliesThroughTheConfiguredEnvironment(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := config(tickRate)
		cfg.Environment = flight.Environment{Wind: true, Humid: true}
		e, err := engine.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer run(e)()
		submit(t, e, flight.NewGoTo(waypoint(t, 0, 0.009, 1100))) // east, so downwind, and up

		time.Sleep(time.Second)
		synctest.Wait()
		got := e.Latest().Aircraft
		if math.Abs(got.GroundSpeed-(flight.DefaultSpeed+flight.WindSpeed)) > 1e-9 || got.VerticalSpeed != flight.HumidClimbRate {
			t.Errorf("ground speed %v, vertical speed %v; want %v with the tailwind and %v in humid air",
				got.GroundSpeed, got.VerticalSpeed, flight.DefaultSpeed+flight.WindSpeed, flight.HumidClimbRate)
		}
	})
}

func TestNewCommandReplacesTheActiveOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		defer run(e)()

		submit(t, e, flight.NewGoTo(waypoint(t, 1, 0, 1000))) // north
		time.Sleep(time.Second)
		south := waypoint(t, -1, 0, 1000)
		id := submit(t, e, flight.NewGoTo(south))
		time.Sleep(time.Second)
		synctest.Wait()

		snap := e.Latest()
		if id != 2 || snap.Command.ID != 2 || snap.Command.Progress.Target != south {
			t.Errorf("latest command = %+v, want ID 2 toward %+v", snap.Command, south)
		}
		if snap.Aircraft.Heading != 180 {
			t.Errorf("heading = %v, want 180 toward the replacement target", snap.Aircraft.Heading)
		}
	})
}

func TestConcurrentSubmissionsGetUniqueOrderedIDsAndTheLastAcceptedWins(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		defer run(e)()

		const submitters = 50
		targetByID := make(map[uint64]flight.Waypoint)
		var mu sync.Mutex
		var wg sync.WaitGroup
		for i := range submitters {
			wg.Go(func() {
				target := waypoint(t, float64(i)/100, 0, 1000)
				id, err := e.Submit(context.Background(), flight.NewGoTo(target))
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if _, dup := targetByID[id]; dup {
					t.Errorf("ID %d given twice", id)
				}
				targetByID[id] = target
			})
		}
		wg.Wait()

		for id := uint64(1); id <= submitters; id++ {
			if _, ok := targetByID[id]; !ok {
				t.Errorf("ID %d was never given out", id)
			}
		}
		snap := e.Latest()
		if snap.Command.ID != submitters || snap.Command.Progress.Target != targetByID[submitters] {
			t.Errorf("active command = %+v, want the last accepted, ID %d", snap.Command, submitters)
		}
		if snap.CommandsAccepted != submitters {
			t.Errorf("commands accepted = %d, want %d", snap.CommandsAccepted, submitters)
		}
	})
}

func TestSubmitReturnsErrBusyWhenTheQueueStaysFull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t) // not running, so nothing drains the queue
		ctx, cancel := context.WithCancel(context.Background())
		cmd := flight.NewGoTo(waypoint(t, 1, 1, 1000))

		// Fill the queue. These submitters wait for a reply that never comes.
		var wg sync.WaitGroup
		for range 16 {
			wg.Go(func() { _, _ = e.Submit(ctx, cmd) })
		}
		synctest.Wait()

		began := time.Now()
		_, err := e.Submit(context.Background(), cmd)
		if !errors.Is(err, engine.ErrBusy) {
			t.Errorf("Submit on a full queue = %v, want ErrBusy", err)
		}
		if waited := time.Since(began); waited != engine.SubmitTimeout {
			t.Errorf("waited %v, want exactly %v", waited, engine.SubmitTimeout)
		}

		cancel()
		wg.Wait()
	})
}

func TestSubmitReturnsTheContextErrorWhenTheRequestIsCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t) // not running: the submission is queued but never answered
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := e.Submit(ctx, flight.NewGoTo(waypoint(t, 1, 1, 1000)))
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Submit with a cancelled context = %v, want context.Canceled", err)
		}
	})
}

func TestSubmitAfterStopReturnsErrStoppedAndChangesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		run(e)() // start and stop

		_, err := e.Submit(context.Background(), flight.NewGoTo(waypoint(t, 1, 1, 1000)))
		if !errors.Is(err, engine.ErrStopped) {
			t.Errorf("Submit after stop = %v, want ErrStopped", err)
		}
		if snap := e.Latest(); snap.Command != nil {
			t.Errorf("command %+v applied after stop", snap.Command)
		}
	})
}

func TestRunStopsPromptlyWhenItsContextIsCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		ctx, cancel := context.WithCancel(context.Background())
		go e.Run(ctx)
		time.Sleep(time.Second)

		cancel()
		<-e.Done() // a Run that failed to return would deadlock the bubble and fail the test
		ticks := e.Latest().Ticks

		time.Sleep(time.Second)
		if e.Latest().Ticks != ticks {
			t.Error("engine kept ticking after it stopped")
		}
	})
}

func config(tickRate int) engine.Config {
	return engine.Config{TickRate: tickRate, Start: start, Logger: slog.New(slog.DiscardHandler)}
}

func newEngine(t *testing.T) *engine.Engine {
	t.Helper()
	e, err := engine.New(config(tickRate))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// run starts e and returns a function that stops it and waits until it has stopped.
func run(e *engine.Engine) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	go e.Run(ctx)
	return func() {
		cancel()
		<-e.Done()
	}
}

func submit(t *testing.T, e *engine.Engine, cmd flight.Command) uint64 {
	t.Helper()
	id, err := e.Submit(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func waypoint(t *testing.T, lat, lon, alt float64) flight.Waypoint {
	t.Helper()
	wp, err := flight.NewWaypoint(lat, lon, alt, flight.DefaultSpeed)
	if err != nil {
		t.Fatal(err)
	}
	return wp
}
