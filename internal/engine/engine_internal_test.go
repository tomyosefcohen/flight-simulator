package engine

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

// The engine sends a command's ID and then stops. A submitter can observe both
// at once; it must still report the command as accepted, because it was.
// Scheduling cannot force that interleaving through Submit, so this test
// recreates it directly.
func TestAwaitAcceptancePrefersAnIDThatArrivedBeforeTheStop(t *testing.T) {
	e := &Engine{done: make(chan struct{})}
	reply := make(chan uint64, 1)
	reply <- 7
	close(e.done)

	for range 100 { // the select picks among ready cases at random
		id, err := e.awaitAcceptance(context.Background(), reply)
		if err != nil || id != 7 {
			t.Fatalf("awaitAcceptance = %d, %v; want 7, nil", id, err)
		}
		reply <- 7
	}
}

func TestAwaitAcceptanceReportsErrStoppedWhenNoIDArrived(t *testing.T) {
	e := &Engine{done: make(chan struct{})}
	close(e.done)

	if _, err := e.awaitAcceptance(context.Background(), make(chan uint64, 1)); err != ErrStopped {
		t.Errorf("awaitAcceptance = %v, want ErrStopped", err)
	}
}

// Through Submit, a stopped engine or a cancelled context races a queue that
// still has room, and select picks a ready case at random, so either may win.
// These tests leave enqueue no room, so each refusal is taken every time.

func TestEnqueueReportsErrStoppedWhenTheEngineHasStopped(t *testing.T) {
	e := &Engine{commands: make(chan submission), done: make(chan struct{})}
	close(e.done)

	if err := e.enqueue(context.Background(), submission{}); err != ErrStopped {
		t.Errorf("enqueue = %v, want ErrStopped", err)
	}
}

func TestEnqueueReportsTheContextErrorWhenTheRequestIsCancelled(t *testing.T) {
	e := &Engine{commands: make(chan submission), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := e.enqueue(ctx, submission{}); err != context.Canceled {
		t.Errorf("enqueue = %v, want context.Canceled", err)
	}
}

// A tick is handled after the ticker fires, so its time can be earlier than a
// snapshot published in between. Virtual time cannot show this, because there
// the two times are equal, so this test passes an earlier tick time directly.
func TestTickSnapshotIsNotStampedBeforeThePreviousOne(t *testing.T) {
	e, err := New(Config{TickRate: 20, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	previous := e.Latest().Timestamp
	fired := previous.Add(-time.Second)

	e.tick(fired)

	snap := e.Latest()
	if snap.Timestamp.Before(previous) {
		t.Errorf("snapshot stamped %v, before the previous snapshot at %v", snap.Timestamp, previous)
	}
	if !snap.LastTick.Equal(fired) {
		t.Errorf("LastTick = %v, want the tick time %v", snap.LastTick, fired)
	}
}
