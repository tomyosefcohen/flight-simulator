package flight_test

import (
	"math"
	"testing"
	"time"

	"flightsim/internal/flight"
	"flightsim/internal/geo"
)

// tick is the step used by most tests: the default 20 Hz tick rate.
const tick = 50 * time.Millisecond

func TestNewSimulationStartsInTheGivenStateWithNoCommand(t *testing.T) {
	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})

	want := flight.Aircraft{Position: flight.Position{Lat: 32.0, Lon: 34.9, Alt: 1000}}
	if got := sim.Aircraft(); got != want {
		t.Errorf("Aircraft() = %+v, want %+v", got, want)
	}
	if _, ok := sim.Progress(); ok {
		t.Error("Progress() reported a command before any was started")
	}
}

func TestIdleAircraftHoldsPosition(t *testing.T) {
	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	before := sim.Aircraft()

	for range 100 {
		if event := sim.Step(tick); event != flight.NoEvent {
			t.Fatalf("Step() = %v while idle, want NoEvent", event)
		}
	}
	if after := sim.Aircraft(); after != before {
		t.Errorf("idle aircraft changed from %+v to %+v", before, after)
	}
}

func TestGoToStepMovesTowardTargetAtCommandedSpeedAndClimbRate(t *testing.T) {
	start := flight.Aircraft{Position: flight.Position{Lat: 0, Lon: 0, Alt: 1000}}
	sim := flight.NewSimulation(start, flight.Environment{})
	sim.Start(flight.NewGoTo(waypoint(t, 0, 1, 2000, 150)))

	sim.Step(time.Second)

	got := sim.Aircraft()
	moved := geo.Distance(geo.Point{}, geo.Point{Lat: got.Position.Lat, Lon: got.Position.Lon})
	assertClose(t, "distance moved", moved, 150)
	assertClose(t, "heading", got.Heading, 90)
	assertClose(t, "ground speed", got.GroundSpeed, 150)
	assertClose(t, "altitude", got.Position.Alt, 1000+flight.ClimbRate)
	assertClose(t, "vertical speed", got.VerticalSpeed, flight.ClimbRate)
}

func TestGoToArrivesExactlyOnTargetAndCompletes(t *testing.T) {
	start := flight.Aircraft{Position: flight.Position{Lat: 0, Lon: 0, Alt: 1000}}
	north := destination(start.Position, 0, 1000)
	target := waypoint(t, north.Lat, north.Lon, north.Alt, 100)
	sim := flight.NewSimulation(start, flight.Environment{})
	sim.Start(flight.NewGoTo(target))

	// 1000 m at 100 m/s is exactly 10 one-second steps.
	for i := 1; i <= 9; i++ {
		if event := sim.Step(time.Second); event != flight.NoEvent {
			t.Fatalf("step %d: event %v before arrival", i, event)
		}
	}
	if event := sim.Step(time.Second); event != flight.CommandCompleted {
		t.Fatalf("step 10: event %v, want CommandCompleted", event)
	}

	got := sim.Aircraft()
	if got.Position != target.Position {
		t.Errorf("position %+v, want exactly %+v", got.Position, target.Position)
	}
	if got.GroundSpeed != 0 || got.VerticalSpeed != 0 {
		t.Errorf("speeds after completion = %v, %v; want 0, 0", got.GroundSpeed, got.VerticalSpeed)
	}
	progress, _ := sim.Progress()
	if !progress.Completed || progress.Kind != flight.GoTo || progress.Target != target {
		t.Errorf("Progress() = %+v, want completed go-to of %+v", progress, target)
	}
}

func TestStepNeverOvershootsEvenWhenOneStepExceedsTheRemainingDistance(t *testing.T) {
	start := flight.Aircraft{Position: flight.Position{Lat: 0, Lon: 0, Alt: 1000}}
	target := waypoint(t, 0.01, 0.01, 1500, 300)
	sim := flight.NewSimulation(start, flight.Environment{})
	sim.Start(flight.NewGoTo(target))

	if event := sim.Step(time.Hour); event != flight.CommandCompleted {
		t.Fatalf("event %v, want CommandCompleted in one long step", event)
	}
	if got := sim.Aircraft().Position; got != target.Position {
		t.Errorf("position %+v, want exactly %+v", got, target.Position)
	}
}

func TestRemainingDistanceAndHeightShrinkEveryStepUntilArrival(t *testing.T) {
	start := flight.Aircraft{Position: flight.Position{Lat: 31.5, Lon: 34.5, Alt: 5000}}
	target := waypoint(t, 32.1, 35.2, 1200, 250)
	sim := flight.NewSimulation(start, flight.Environment{})
	sim.Start(flight.NewGoTo(target))

	lastDistance, lastHeight := math.Inf(1), math.Inf(1)
	for step := 1; ; step++ {
		if step > 100_000 {
			t.Fatal("did not arrive")
		}
		event := sim.Step(tick)
		pos := sim.Aircraft().Position
		distance := geo.Distance(geo.Point{Lat: pos.Lat, Lon: pos.Lon}, geo.Point{Lat: target.Position.Lat, Lon: target.Position.Lon})
		height := math.Abs(target.Position.Alt - pos.Alt)

		if distance > 0 && distance >= lastDistance {
			t.Fatalf("step %d: distance %v did not shrink from %v", step, distance, lastDistance)
		}
		if height > 0 && height >= lastHeight {
			t.Fatalf("step %d: height %v did not shrink from %v", step, height, lastHeight)
		}
		lastDistance, lastHeight = distance, height
		if event == flight.CommandCompleted {
			return
		}
	}
}

func TestOverheadTargetIsReachedByAVerticalMoveWithHeadingKept(t *testing.T) {
	start := flight.Aircraft{Position: flight.Position{Lat: 10, Lon: 10, Alt: 1000}, Heading: 123}
	sim := flight.NewSimulation(start, flight.Environment{})
	sim.Start(flight.NewGoTo(waypoint(t, 10, 10, 1100, 100)))

	// 100 m at 20 m/s is exactly 5 one-second steps.
	for i := 1; i <= 4; i++ {
		sim.Step(time.Second)
		got := sim.Aircraft()
		if got.GroundSpeed != 0 || got.Heading != 123 || got.Position.Lat != 10 || got.Position.Lon != 10 {
			t.Fatalf("step %d: aircraft moved horizontally or turned: %+v", i, got)
		}
		assertClose(t, "vertical speed", got.VerticalSpeed, flight.ClimbRate)
	}
	if event := sim.Step(time.Second); event != flight.CommandCompleted {
		t.Fatalf("event %v, want CommandCompleted", event)
	}
	if alt := sim.Aircraft().Position.Alt; alt != 1100 {
		t.Errorf("altitude %v, want 1100", alt)
	}
}

func TestTargetAltitudeReachedFirstThenFliesLevel(t *testing.T) {
	start := flight.Aircraft{Position: flight.Position{Lat: 0, Lon: 0, Alt: 1000}}
	sim := flight.NewSimulation(start, flight.Environment{})
	sim.Start(flight.NewGoTo(waypoint(t, 0, 0.1, 980, 100))) // about 11 km, 20 m lower

	sim.Step(time.Second) // descends the full 20 m in the first second
	sim.Step(time.Second)

	got := sim.Aircraft()
	if got.Position.Alt != 980 || got.VerticalSpeed != 0 {
		t.Errorf("altitude %v at %v m/s, want level at 980", got.Position.Alt, got.VerticalSpeed)
	}
	assertClose(t, "ground speed", got.GroundSpeed, 100)
}

func TestGoToCurrentPositionCompletesOnTheFirstStep(t *testing.T) {
	start := flight.InitialAircraft()
	sim := flight.NewSimulation(start, flight.Environment{})
	p := start.Position
	sim.Start(flight.NewGoTo(waypoint(t, p.Lat, p.Lon, p.Alt, 100)))

	if event := sim.Step(tick); event != flight.CommandCompleted {
		t.Errorf("event %v, want CommandCompleted", event)
	}
}

func TestCompletedCommandHoldsPosition(t *testing.T) {
	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	sim.Start(flight.NewGoTo(waypoint(t, 32.001, 34.9, 1010, 100)))
	flyUntilCompleted(t, sim, tick)
	held := sim.Aircraft()

	for range 100 {
		if event := sim.Step(tick); event != flight.NoEvent {
			t.Fatalf("event %v after completion, want NoEvent", event)
		}
	}
	if got := sim.Aircraft(); got != held {
		t.Errorf("aircraft changed after completion from %+v to %+v", held, got)
	}
}

func TestStartReplacesTheActiveCommand(t *testing.T) {
	start := flight.Aircraft{Position: flight.Position{Lat: 0, Lon: 0, Alt: 1000}}
	sim := flight.NewSimulation(start, flight.Environment{})
	sim.Start(flight.NewGoTo(waypoint(t, 1, 0, 1000, 100))) // north
	sim.Step(time.Second)

	south := waypoint(t, -1, 0, 1000, 100)
	sim.Start(flight.NewGoTo(south))
	sim.Step(time.Second)

	if heading := sim.Aircraft().Heading; heading != 180 {
		t.Errorf("heading %v after replacement, want 180", heading)
	}
	progress, _ := sim.Progress()
	if progress.Target != south || progress.Completed {
		t.Errorf("Progress() = %+v, want active toward %+v", progress, south)
	}
}

func TestStartAfterCompletionFliesTheNewCommand(t *testing.T) {
	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	sim.Start(flight.NewGoTo(waypoint(t, 32.001, 34.9, 1000, 100)))
	flyUntilCompleted(t, sim, tick)

	next := waypoint(t, 32.002, 34.9, 1000, 100)
	sim.Start(flight.NewGoTo(next))
	flyUntilCompleted(t, sim, tick)

	if got := sim.Aircraft().Position; got != next.Position {
		t.Errorf("position %+v, want %+v", got, next.Position)
	}
}

func TestNonPositiveStepChangesNothing(t *testing.T) {
	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	sim.Start(flight.NewGoTo(waypoint(t, 33, 35, 2000, 100)))
	before := sim.Aircraft()

	sim.Step(0)
	sim.Step(-time.Second)

	if got := sim.Aircraft(); got != before {
		t.Errorf("aircraft changed from %+v to %+v", before, got)
	}
}

func TestFlightAcrossTheAntimeridianTakesTheShortWay(t *testing.T) {
	for _, direction := range []struct {
		name               string
		fromLon, toLon     float64
		wantHeadingDegrees float64
	}{
		{"eastbound", 179.99, -179.99, 90},
		{"westbound", -179.99, 179.99, 270},
	} {
		t.Run(direction.name, func(t *testing.T) {
			sim := flight.NewSimulation(flight.Aircraft{Position: flight.Position{Lat: 0, Lon: direction.fromLon, Alt: 1000}}, flight.Environment{})
			target := waypoint(t, 0, direction.toLon, 1000, 100)
			sim.Start(flight.NewGoTo(target))

			for step := 1; ; step++ {
				if step > 1000 {
					t.Fatal("did not arrive")
				}
				event := sim.Step(tick)
				got := sim.Aircraft()
				if math.Abs(got.Position.Lon) < 179.98 {
					t.Fatalf("step %d: longitude %v, the aircraft went the long way round", step, got.Position.Lon)
				}
				if event == flight.CommandCompleted {
					break
				}
				assertClose(t, "heading", got.Heading, direction.wantHeadingDegrees)
			}
			if got := sim.Aircraft().Position; got != target.Position {
				t.Errorf("position %+v, want %+v", got, target.Position)
			}
		})
	}
}

func TestFlightToAndFromThePole(t *testing.T) {
	pole := waypoint(t, 90, 0, 1000, 300)
	sim := flight.NewSimulation(flight.Aircraft{Position: flight.Position{Lat: 89.99, Lon: 45, Alt: 1000}}, flight.Environment{})
	sim.Start(flight.NewGoTo(pole))
	flyUntilCompleted(t, sim, tick)
	if got := sim.Aircraft().Position; got != pole.Position {
		t.Fatalf("position %+v, want the pole %+v", got, pole.Position)
	}

	away := waypoint(t, 89.99, -120, 1000, 300)
	sim.Start(flight.NewGoTo(away))
	flyUntilCompleted(t, sim, tick)
	if got := sim.Aircraft().Position; got != away.Position {
		t.Errorf("position %+v, want %+v", got, away.Position)
	}
}

// waypoint builds a waypoint from values the test knows to be valid.
func waypoint(t *testing.T, lat, lon, alt, speed float64) flight.Waypoint {
	t.Helper()
	wp, err := flight.NewWaypoint(lat, lon, alt, speed)
	if err != nil {
		t.Fatalf("NewWaypoint(%v, %v, %v, %v): %v", lat, lon, alt, speed, err)
	}
	return wp
}

// destination returns the position reached by flying distance meters from p along bearing, at p's altitude.
func destination(p flight.Position, bearing, distance float64) flight.Position {
	to := geo.Destination(geo.Point{Lat: p.Lat, Lon: p.Lon}, bearing, distance)
	return flight.Position{Lat: to.Lat, Lon: to.Lon, Alt: p.Alt}
}

// flyUntilCompleted steps the simulation until its command completes, failing after a generous limit.
func flyUntilCompleted(t *testing.T, sim *flight.Simulation, dt time.Duration) {
	t.Helper()
	for range 1_000_000 {
		if sim.Step(dt) == flight.CommandCompleted {
			return
		}
	}
	t.Fatal("command did not complete")
}

func assertClose(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("%s = %.9f, want %.9f", what, got, want)
	}
}
