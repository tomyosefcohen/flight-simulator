package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"flightsim/internal/api"
	"flightsim/internal/engine"
)

func TestStreamSendsTheCurrentStateThenEveryTick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		stream := openStream(h)
		synctest.Wait()
		time.Sleep(3 * time.Second / tickRate)
		synctest.Wait()
		stream.disconnect()

		if ct := stream.Header().Get("Content-Type"); ct != "text/event-stream" {
			t.Errorf("Content-Type = %q, want text/event-stream", ct)
		}
		if stream.status != http.StatusOK {
			t.Errorf("status %d, want 200", stream.status)
		}
		events := stream.events()
		if len(events) != 4 {
			t.Fatalf("got %d events, want 4: the current state and three ticks", len(events))
		}
		var previous time.Time
		for i, event := range events {
			data, ok := strings.CutPrefix(event.text, "data: ")
			if !ok || !strings.HasSuffix(data, "\n\n") {
				t.Fatalf("event %d is not a single SSE data line: %q", i, event.text)
			}
			var state struct {
				Lat       float64   `json:"lat"`
				Timestamp time.Time `json:"timestamp"`
			}
			if err := json.Unmarshal([]byte(data), &state); err != nil || state.Lat != start.Position.Lat {
				t.Fatalf("event %d does not hold the state: %q (%v)", i, data, err)
			}
			if i > 0 && !state.Timestamp.After(previous) {
				t.Errorf("event %d is not newer than event %d", i, i-1)
			}
			previous = state.Timestamp
			if event.deadlineIn != 5*time.Second {
				t.Errorf("event %d was written with %v left before its deadline, want its own 5s", i, event.deadlineIn)
			}
		}
	})
}

func TestStreamsAreLimitedAndADisconnectedClientFreesItsPlace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		streams := make([]*streamRecorder, engine.MaxSubscribers)
		for i := range streams {
			streams[i] = openStream(h)
		}
		synctest.Wait()

		rec := send(h, "GET", "/stream", "")
		assertError(t, rec, http.StatusServiceUnavailable, "busy", "too many open streams; retry shortly")
		if got := rec.Header().Get("Retry-After"); got != "1" {
			t.Errorf("Retry-After = %q, want 1", got)
		}

		streams[0].disconnect() // returns once the handler has ended
		streams[0] = openStream(h)
		synctest.Wait()
		if len(streams[0].events()) == 0 {
			t.Error("a new stream got no events after a place was freed")
		}

		for _, s := range streams {
			s.disconnect()
		}
	})
}

func TestStreamEndsWhenAWriteMissesItsDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		began := time.Now()
		stream := openStalledStream(h) // its client never takes any data
		<-stream.ended

		if took := time.Since(began); took != 5*time.Second {
			t.Errorf("stream ended after %v, want the 5s write deadline", took)
		}
	})
}

func TestCloseStreamsEndsOpenStreamsAndRefusesNewOnes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()
		streams := []*streamRecorder{openStream(h), openStream(h)}
		synctest.Wait()

		h.CloseStreams()
		h.CloseStreams() // safe to repeat

		for _, s := range streams {
			<-s.ended
		}
		assertError(t, send(h, "GET", "/stream", ""), http.StatusServiceUnavailable, "unavailable", "the server is shutting down")
	})
}

func TestStreamEndsWhenTheSimulatorStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		stream := openStream(h)
		synctest.Wait()

		stop()

		<-stream.ended
		assertError(t, send(h, "GET", "/stream", ""), http.StatusServiceUnavailable, "unavailable", "the simulator has stopped")
	})
}

// streamRecorder is a ResponseWriter for stream tests. It records every event
// with how long was left before the write deadline set for it. When stalled,
// it behaves like a client that never reads: each write blocks until its
// deadline and then fails, as a network connection does.
type streamRecorder struct {
	header  http.Header
	stalled bool
	cancel  context.CancelFunc
	ended   chan struct{} // closed when the handler returns

	mu       sync.Mutex
	status   int
	deadline time.Time
	written  []recordedEvent
}

type recordedEvent struct {
	text       string
	deadlineIn time.Duration
}

func openStream(h *api.Handler) *streamRecorder { return startStream(h, false) }

func openStalledStream(h *api.Handler) *streamRecorder { return startStream(h, true) }

func startStream(h *api.Handler, stalled bool) *streamRecorder {
	ctx, cancel := context.WithCancel(context.Background())
	s := &streamRecorder{header: http.Header{}, stalled: stalled, cancel: cancel, ended: make(chan struct{})}
	go func() {
		defer close(s.ended)
		h.ServeHTTP(s, httptest.NewRequestWithContext(ctx, "GET", "/stream", nil))
	}()
	return s
}

// disconnect cancels the request, as a client hanging up does, and waits for the handler to end.
func (s *streamRecorder) disconnect() {
	s.cancel()
	<-s.ended
}

func (s *streamRecorder) events() []recordedEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedEvent(nil), s.written...)
}

func (s *streamRecorder) Header() http.Header { return s.header }

func (s *streamRecorder) WriteHeader(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

func (s *streamRecorder) Write(p []byte) (int, error) {
	s.mu.Lock()
	deadline := s.deadline
	if !s.stalled {
		s.written = append(s.written, recordedEvent{text: string(p), deadlineIn: time.Until(deadline)})
	}
	s.mu.Unlock()

	if s.stalled {
		time.Sleep(time.Until(deadline))
		return 0, os.ErrDeadlineExceeded
	}
	return len(p), nil
}

func (s *streamRecorder) Flush() {}

func (s *streamRecorder) SetWriteDeadline(deadline time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deadline = deadline
	return nil
}
