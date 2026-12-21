package flight_test

import (
	"strings"
	"testing"
	"time"

	"flightsim/internal/flight"
)

func TestNewTrajectoryRejectsInvalidRoutes(t *testing.T) {
	a := waypoint(t, 10, 10, 1000, 100)
	nearA := waypoint(t, 10.000001, 10, 1000.5, 100) // about 0.1 m away: the same place
	tests := []struct {
		name      string
		route     []flight.Waypoint
		loop      bool
		wantField string
	}{
		{"empty route", nil, false, "waypoints"},
		{"empty looping route", []flight.Waypoint{}, true, "waypoints"},
		{"looping a single waypoint", []flight.Waypoint{a}, true, "loop"},
		{"looping duplicates", []flight.Waypoint{a, a, a}, true, "loop"},
		{"looping points within tolerance", []flight.Waypoint{a, nearA}, true, "loop"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := flight.NewTrajectory(tt.route, tt.loop)
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !strings.HasPrefix(err.Error(), tt.wantField+":") {
				t.Errorf("error %q does not start with field %q", err, tt.wantField)
			}
		})
	}
}

func TestNewTrajectoryAcceptsDegenerateRoutesThatCanComplete(t *testing.T) {
	a := waypoint(t, 10, 10, 1000, 100)
	for _, route := range [][]flight.Waypoint{{a}, {a, a}} {
		if _, err := flight.NewTrajectory(route, false); err != nil {
			t.Errorf("NewTrajectory(%d waypoints, no loop) returned %v", len(route), err)
		}
	}
}

func TestNewTrajectoryIsUnaffectedByLaterChangesToTheCallersSlice(t *testing.T) {
	target := waypoint(t, 32.001, 34.9, 1000, 100)
	route := []flight.Waypoint{target}
	cmd, err := flight.NewTrajectory(route, false)
	if err != nil {
		t.Fatal(err)
	}
	route[0] = waypoint(t, -10, -10, 0, 100)

	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	sim.Start(cmd)
	flyUntilCompleted(t, sim, tick)
	if got := sim.Aircraft().Position; got != target.Position {
		t.Errorf("flew to %+v, want the original %+v", got, target.Position)
	}
}

func TestTrajectoryVisitsWaypointsInOrderThenCompletes(t *testing.T) {
	route := []flight.Waypoint{
		waypoint(t, 32.01, 34.9, 1100, 150),
		waypoint(t, 32.01, 34.91, 1200, 150),
		waypoint(t, 32.0, 34.91, 1000, 150),
	}
	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	sim.Start(trajectory(t, route, false))

	for i, want := range route {
		wantEvent := flight.WaypointReached
		if i == len(route)-1 {
			wantEvent = flight.CommandCompleted
		}
		event := stepUntilEvent(t, sim, tick)
		if event != wantEvent {
			t.Fatalf("waypoint %d: event %v, want %v", i, event, wantEvent)
		}
		if got := sim.Aircraft().Position; got != want.Position {
			t.Fatalf("waypoint %d: position %+v, want %+v", i, got, want.Position)
		}
	}

	progress, _ := sim.Progress()
	want := flight.Progress{
		Kind: flight.Trajectory, Target: route[2], WaypointIndex: 2, WaypointCount: 3, Completed: true,
	}
	if progress != want {
		t.Errorf("Progress() = %+v, want %+v", progress, want)
	}
}

func TestEachWaypointsSpeedAppliesToTheLegTowardIt(t *testing.T) {
	slow := waypoint(t, 32.001, 34.9, 1000, 50)
	fast := waypoint(t, 32.002, 34.9, 1000, 200)
	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	sim.Start(trajectory(t, []flight.Waypoint{slow, fast}, false))

	sim.Step(tick)
	assertClose(t, "ground speed toward first waypoint", sim.Aircraft().GroundSpeed, 50)

	stepUntilEvent(t, sim, tick)
	sim.Step(tick)
	assertClose(t, "ground speed toward second waypoint", sim.Aircraft().GroundSpeed, 200)
}

func TestEachStepReachesAtMostOneWaypoint(t *testing.T) {
	a := waypoint(t, 32.0001, 34.9, 1000, 300)
	b := waypoint(t, 32.0002, 34.9, 1000, 300)
	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	sim.Start(trajectory(t, []flight.Waypoint{a, a, b}, false))

	// Even an hour-long step, which could cover the whole route, reaches one waypoint.
	wantEvents := []flight.Event{flight.WaypointReached, flight.WaypointReached, flight.CommandCompleted}
	for i, want := range wantEvents {
		if got := sim.Step(time.Hour); got != want {
			t.Fatalf("step %d: event %v, want %v", i+1, got, want)
		}
	}
}

func TestLoopingTrajectoryReturnsToTheFirstWaypointAndNeverCompletes(t *testing.T) {
	route := []flight.Waypoint{
		waypoint(t, 32.001, 34.9, 1000, 300),
		waypoint(t, 32.001, 34.901, 1000, 300),
	}
	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	sim.Start(trajectory(t, route, true))

	// Three laps: the target index cycles 1, 0, 1, 0, ... after each waypoint.
	for reached := range 6 {
		if event := stepUntilEvent(t, sim, tick); event != flight.WaypointReached {
			t.Fatalf("waypoint #%d: event %v, want WaypointReached", reached, event)
		}
		progress, _ := sim.Progress()
		if wantIndex := (reached + 1) % 2; progress.WaypointIndex != wantIndex || progress.Completed || !progress.Loop {
			t.Fatalf("waypoint #%d: Progress() = %+v, want active looping toward index %d", reached, progress, wantIndex)
		}
	}
}

func trajectory(t *testing.T, route []flight.Waypoint, loop bool) flight.Command {
	t.Helper()
	cmd, err := flight.NewTrajectory(route, loop)
	if err != nil {
		t.Fatalf("NewTrajectory: %v", err)
	}
	return cmd
}

// stepUntilEvent steps the simulation until a step produces an event, and returns it.
func stepUntilEvent(t *testing.T, sim *flight.Simulation, dt time.Duration) flight.Event {
	t.Helper()
	for range 1_000_000 {
		if event := sim.Step(dt); event != flight.NoEvent {
			return event
		}
	}
	t.Fatal("no event")
	return flight.NoEvent
}
