package flight_test

import (
	"fmt"
	"math"
	"testing"
	"time"

	"flightsim/internal/flight"
	"flightsim/internal/geo"
)

var windy = flight.Environment{Wind: true}

// at returns an aircraft at rest at the given position.
func at(lat, lon, alt float64) flight.Aircraft {
	return flight.Aircraft{Position: flight.Position{Lat: lat, Lon: lon, Alt: alt}}
}

// horizontalDistance is the distance in meters between a and b over the ground.
func horizontalDistance(a, b flight.Position) float64 {
	return geo.Distance(geo.Point{Lat: a.Lat, Lon: a.Lon}, geo.Point{Lat: b.Lat, Lon: b.Lon})
}

func TestWindAddsToOrSubtractsFromGroundSpeedAlongTheWind(t *testing.T) {
	tests := []struct {
		name            string
		from, to        flight.Aircraft
		wantHeading     float64
		wantGroundSpeed float64
	}{
		{"tailwind", at(0, 0, 1000), at(0, 0.1, 1000), 90, 100 + flight.WindSpeed},
		{"headwind", at(0, 0.1, 1000), at(0, 0, 1000), 270, 100 - flight.WindSpeed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sim := flight.NewSimulation(tt.from, windy)
			to := tt.to.Position
			sim.Start(flight.NewGoTo(waypoint(t, to.Lat, to.Lon, to.Alt, 100)))
			sim.Step(time.Second)

			got := sim.Aircraft()
			assertClose(t, "heading", got.Heading, tt.wantHeading)
			assertClose(t, "ground speed", got.GroundSpeed, tt.wantGroundSpeed)
			assertClose(t, "distance flown", horizontalDistance(tt.from.Position, got.Position), tt.wantGroundSpeed)
			assertClose(t, "latitude", got.Position.Lat, 0)
		})
	}
}

func TestCrosswindPushesTheGroundTrackDownwindWhileTheAircraftAimsAtTheTarget(t *testing.T) {
	north := waypoint(t, 0.1, 0, 1000, 100)
	calm := flight.NewSimulation(at(0, 0, 1000), flight.Environment{})
	blown := flight.NewSimulation(at(0, 0, 1000), windy)
	for _, sim := range []*flight.Simulation{calm, blown} {
		sim.Start(flight.NewGoTo(north))
		sim.Step(time.Second)
	}

	got := blown.Aircraft()
	assertClose(t, "heading", got.Heading, 0)
	assertClose(t, "ground speed", got.GroundSpeed, math.Hypot(100, flight.WindSpeed))
	drift := calm.Aircraft().Position
	assertClose(t, "drift from the still-air position", horizontalDistance(drift, got.Position), flight.WindSpeed)
	if bearing := geo.InitialBearing(geo.Point{Lat: drift.Lat, Lon: drift.Lon}, geo.Point{Lat: got.Position.Lat, Lon: got.Position.Lon}); math.Abs(bearing-(flight.WindFrom-180)) > 1e-4 {
		t.Errorf("drift toward %v degrees, want downwind (%v)", bearing, flight.WindFrom-180)
	}
}

// Above the wind speed, wind bends the path but every step still gets closer,
// and the aircraft arrives exactly, from every direction and at either tick rate.
// At 10 Hz the wind alone moves the aircraft 1.5 m a tick, more than the tolerance.
func TestWindArrivalIsExactAndTheDistanceShrinksEveryStep(t *testing.T) {
	start := flight.Position{Lat: 32, Lon: 34.9, Alt: 1000}
	for _, speed := range []float64{100, flight.WindSpeed + 1} {
		for _, dt := range []time.Duration{50 * time.Millisecond, 100 * time.Millisecond} {
			for bearing := 0.0; bearing < 360; bearing += 45 {
				t.Run(fmt.Sprintf("%v m/s every %v toward %v", speed, dt, bearing), func(t *testing.T) {
					target := destination(start, bearing, 1000)
					target.Alt = 1200
					sim := flight.NewSimulation(flight.Aircraft{Position: start}, windy)
					sim.Start(flight.NewGoTo(waypoint(t, target.Lat, target.Lon, target.Alt, speed)))

					previous := horizontalDistance(start, target)
					for range 1_000_000 {
						if sim.Step(dt) == flight.CommandCompleted {
							if got := sim.Aircraft().Position; got != target {
								t.Fatalf("completed at %+v, want exactly %+v", got, target)
							}
							return
						}
						distance := horizontalDistance(sim.Aircraft().Position, target)
						if distance >= previous && distance != 0 {
							t.Fatalf("distance grew or held: %v m after %v m", distance, previous)
						}
						previous = distance
					}
					t.Fatal("command did not complete")
				})
			}
		}
	}
}

func TestALongStepInWindStopsAtTheClosestPointAndNeverPassesTheTarget(t *testing.T) {
	t.Run("crosswind", func(t *testing.T) {
		target := waypoint(t, 0.1, 0, 1000, 100)
		sim := flight.NewSimulation(at(0, 0, 1000), windy)
		sim.Start(flight.NewGoTo(target))
		before := horizontalDistance(sim.Aircraft().Position, target.Position)

		sim.Step(time.Hour)

		// The ground track is off the aim by an angle whose sine is wind / ground speed.
		got := sim.Aircraft().Position
		want := before * flight.WindSpeed / math.Hypot(100, flight.WindSpeed)
		if d := horizontalDistance(got, target.Position); math.Abs(d-want) > 1 {
			t.Errorf("after one hour-long step: %v m from the target, want the closest approach, %v m", d, want)
		}
		if got.Lat >= target.Position.Lat {
			t.Errorf("latitude %v: passed the target at %v", got.Lat, target.Position.Lat)
		}
		for steps := 1; sim.Step(time.Hour) != flight.CommandCompleted; steps++ {
			if steps == 10 {
				t.Fatal("did not arrive within 10 hour-long steps")
			}
		}
		if got := sim.Aircraft().Position; got != target.Position {
			t.Errorf("completed at %+v, want exactly %+v", got, target.Position)
		}
	})
	t.Run("tailwind", func(t *testing.T) {
		target := waypoint(t, 0, 0.1, 1000, 100)
		sim := flight.NewSimulation(at(0, 0, 1000), windy)
		sim.Start(flight.NewGoTo(target))

		if event := sim.Step(time.Hour); event != flight.CommandCompleted || sim.Aircraft().Position != target.Position {
			t.Errorf("event %v at %+v, want completed exactly at %+v", event, sim.Aircraft().Position, target.Position)
		}
	})
}

func TestAnAircraftSlowerThanTheWindIsBlownAwayAndKeepsClimbing(t *testing.T) {
	target := waypoint(t, 0, 0, 2000, 10) // upwind
	sim := flight.NewSimulation(at(0, 0.1, 1000), windy)
	sim.Start(flight.NewGoTo(target))

	previous := horizontalDistance(sim.Aircraft().Position, target.Position)
	for i := 1; i <= 10; i++ {
		if event := sim.Step(time.Second); event != flight.NoEvent {
			t.Fatalf("step %d: event %v, want none", i, event)
		}
		got := sim.Aircraft()
		assertClose(t, "heading", got.Heading, 270)
		assertClose(t, "ground speed", got.GroundSpeed, flight.WindSpeed-10)
		assertClose(t, "altitude", got.Position.Alt, 1000+float64(i)*flight.ClimbRate)
		distance := horizontalDistance(got.Position, target.Position)
		assertClose(t, "distance gained by the wind", distance-previous, flight.WindSpeed-10)
		previous = distance
	}
	if p, _ := sim.Progress(); p.Completed {
		t.Error("command completed; want it still active")
	}
}

func TestWindDoesNotMoveAnAircraftThatIsHoldingOrClimbingInPlace(t *testing.T) {
	sim := flight.NewSimulation(flight.InitialAircraft(), windy)
	idle := sim.Aircraft()
	sim.Step(time.Minute)
	if got := sim.Aircraft(); got != idle {
		t.Fatalf("idle aircraft moved in wind: %+v, want %+v", got, idle)
	}

	p := idle.Position
	sim.Start(flight.NewGoTo(waypoint(t, p.Lat, p.Lon, 1500, 100)))
	flyUntilCompleted(t, sim, tick)
	if got := sim.Aircraft().Position; got.Lat != p.Lat || got.Lon != p.Lon || got.Alt != 1500 {
		t.Fatalf("vertical move in wind ended at %+v, want %v, %v at 1500 m", got, p.Lat, p.Lon)
	}

	sim.Start(flight.NewGoTo(waypoint(t, 32.01, 34.9, 1500, 100)))
	sim.Step(time.Second)
	sim.Start(flight.NewStop())
	sim.Step(tick)
	stopped := sim.Aircraft()
	sim.Step(time.Minute)
	if got := sim.Aircraft(); got != stopped {
		t.Errorf("stopped aircraft moved in wind: %+v, want %+v", got, stopped)
	}
}

func TestTrajectoryCompletesInWind(t *testing.T) {
	route := []flight.Waypoint{
		waypoint(t, 32.01, 34.9, 1000, 100),
		waypoint(t, 32.01, 34.92, 1200, 50),
		waypoint(t, 32, 34.92, 1000, 100),
	}
	cmd, err := flight.NewTrajectory(route, false)
	if err != nil {
		t.Fatal(err)
	}
	sim := flight.NewSimulation(flight.InitialAircraft(), windy)
	sim.Start(cmd)

	flyUntilCompleted(t, sim, tick)
	if got, want := sim.Aircraft().Position, route[len(route)-1].Position; got != want {
		t.Errorf("completed at %+v, want exactly %+v", got, want)
	}
}
