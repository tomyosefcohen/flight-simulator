package engine

import (
	"context"
	"errors"
)

// MaxSubscribers bounds the number of open subscriptions, and with it the
// work each tick spends delivering snapshots.
const MaxSubscribers = 64

// ErrTooManySubscribers means MaxSubscribers subscriptions are already open.
var ErrTooManySubscribers = errors.New("too many subscribers")

// Subscription delivers snapshots as the engine publishes them.
//
// Its channel holds at most one snapshot. The engine never waits for a
// subscriber: if the previous snapshot has not been read yet, the engine
// replaces it with the newer one, so a slow subscriber skips straight to the
// latest state.
type Subscription struct {
	updates chan Snapshot
	engine  *Engine
}

type subscribeRequest struct {
	updates chan Snapshot
	reply   chan error // buffered, so the engine never blocks on it
}

// Subscribe opens a subscription. Its channel already holds the latest snapshot.
// It returns ErrTooManySubscribers when MaxSubscribers are open, ErrStopped
// once the engine has stopped, or ctx's error if ctx ends before the engine
// takes the request.
func (e *Engine) Subscribe(ctx context.Context) (*Subscription, error) {
	r := subscribeRequest{updates: make(chan Snapshot, 1), reply: make(chan error, 1)}
	select {
	case e.subscribeRequests <- r:
	case <-e.done:
		return nil, ErrStopped
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	// No ctx here: once the engine holds the request it may register the
	// subscriber, and abandoning it then would leave a subscription that
	// nobody closes. The engine answers within one pass of its loop.
	var err error
	select {
	case err = <-r.reply:
	case <-e.done:
		return nil, ErrStopped // the engine closed every subscription as it stopped
	}
	if err != nil {
		return nil, err
	}
	return &Subscription{updates: r.updates, engine: e}, nil
}

// Updates returns the channel snapshots arrive on. It is closed when the
// subscription is closed or the engine stops.
func (s *Subscription) Updates() <-chan Snapshot {
	return s.updates
}

// Close ends the subscription. It is safe to call more than once, and after
// the engine has stopped.
func (s *Subscription) Close() {
	select {
	case s.engine.unsubscribeRequests <- s.updates:
	case <-s.engine.done:
	}
}

func (e *Engine) addSubscriber(r subscribeRequest) {
	if len(e.subscribers) >= MaxSubscribers {
		r.reply <- ErrTooManySubscribers
		return
	}
	e.subscribers[r.updates] = struct{}{}
	r.updates <- e.Latest()
	e.log.Debug("subscriber added", "subscribers", len(e.subscribers))
	r.reply <- nil
}

func (e *Engine) removeSubscriber(updates chan Snapshot) {
	if _, ok := e.subscribers[updates]; !ok {
		return // already closed
	}
	delete(e.subscribers, updates)
	close(updates)
	e.log.Debug("subscriber removed", "subscribers", len(e.subscribers))
}

func (e *Engine) closeAllSubscriptions() {
	for updates := range e.subscribers {
		close(updates)
	}
	clear(e.subscribers)
}

// deliverLatest puts snap in a subscriber's one-slot channel without ever
// blocking, discarding a previous snapshot the subscriber has not read.
func deliverLatest(updates chan Snapshot, snap Snapshot) {
	select {
	case <-updates:
	default:
	}
	// The engine is the only sender, so after the drain above the slot is free.
	updates <- snap
}
