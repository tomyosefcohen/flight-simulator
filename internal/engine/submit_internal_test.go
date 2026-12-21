package engine

import (
	"context"
	"testing"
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
