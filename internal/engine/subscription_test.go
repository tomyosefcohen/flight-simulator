package engine_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"flightsim/internal/engine"
)

func TestSubscriberReceivesTheCurrentSnapshotImmediately(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		defer run(e)()
		time.Sleep(time.Second)
		synctest.Wait()

		sub := subscribe(t, e)
		defer sub.Close()

		select {
		case snap := <-sub.Updates():
			if snap.Ticks != tickRate {
				t.Errorf("first snapshot has %d ticks, want the current %d", snap.Ticks, tickRate)
			}
		default:
			t.Fatal("no snapshot waiting right after Subscribe")
		}
	})
}

func TestSubscriberThatKeepsUpReceivesEveryTick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		defer run(e)()
		sub := subscribe(t, e)
		defer sub.Close()
		<-sub.Updates() // the snapshot current at subscription

		for want := uint64(1); want <= 5; want++ {
			time.Sleep(time.Second / tickRate)
			if snap := <-sub.Updates(); snap.Ticks != want {
				t.Fatalf("got the snapshot of tick %d, want tick %d", snap.Ticks, want)
			}
		}
	})
}

func TestSlowSubscriberSkipsToTheLatestSnapshotWithoutSlowingTheEngine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		defer run(e)()
		sub := subscribe(t, e)
		defer sub.Close()

		time.Sleep(time.Second) // the subscriber reads nothing meanwhile
		synctest.Wait()

		if ticks := e.Latest().Ticks; ticks != tickRate {
			t.Fatalf("engine ticked %d times, want %d: an unread subscriber slowed it", ticks, tickRate)
		}
		if snap := <-sub.Updates(); snap.Ticks != tickRate {
			t.Errorf("slow subscriber got the snapshot of tick %d, want the latest, %d", snap.Ticks, tickRate)
		}
		select {
		case snap := <-sub.Updates():
			t.Errorf("a second, older snapshot (tick %d) was still queued", snap.Ticks)
		default:
		}
	})
}

func TestSubscribeRefusesMoreThanMaxSubscribers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		defer run(e)()

		subs := make([]*engine.Subscription, engine.MaxSubscribers)
		for i := range subs {
			subs[i] = subscribe(t, e)
		}
		if _, err := e.Subscribe(context.Background()); !errors.Is(err, engine.ErrTooManySubscribers) {
			t.Fatalf("Subscribe beyond the limit = %v, want ErrTooManySubscribers", err)
		}

		subs[0].Close()
		subs[0] = subscribe(t, e) // a freed place can be taken again

		for _, sub := range subs {
			sub.Close()
		}
	})
}

func TestCloseEndsTheSubscriptionAndIsSafeToRepeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		defer run(e)()
		sub := subscribe(t, e)

		sub.Close()
		sub.Close()

		drainUntilClosed(t, sub)
	})
}

func TestStoppingTheEngineClosesEverySubscription(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		stop := run(e)
		subs := []*engine.Subscription{subscribe(t, e), subscribe(t, e), subscribe(t, e)}

		stop()

		for _, sub := range subs {
			drainUntilClosed(t, sub)
			sub.Close() // still safe once the engine has stopped
		}
	})
}

func TestSubscribeAfterStopReturnsErrStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t)
		run(e)() // start and stop

		if _, err := e.Subscribe(context.Background()); !errors.Is(err, engine.ErrStopped) {
			t.Errorf("Subscribe after stop = %v, want ErrStopped", err)
		}
	})
}

func TestSubscribeReturnsTheContextErrorIfTheEngineNeverTakesTheRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine(t) // not running
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()

		if _, err := e.Subscribe(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Subscribe = %v, want context.DeadlineExceeded", err)
		}
	})
}

func subscribe(t *testing.T, e *engine.Engine) *engine.Subscription {
	t.Helper()
	sub, err := e.Subscribe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

// drainUntilClosed reads the subscription until its channel is closed; a
// channel left open would block forever, which synctest reports as a deadlock.
func drainUntilClosed(t *testing.T, sub *engine.Subscription) {
	t.Helper()
	for range sub.Updates() {
	}
}
