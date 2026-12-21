package flight_test

import (
	"math"
	"testing"
	"time"

	"flightsim/internal/flight"
)

func TestHumidAirClimbsAndDescendsMoreSlowlyAndArrivesExactly(t *testing.T) {
	for _, targetAlt := range []float64{1100, 900} {
		sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{Humid: true}) // at 1000 m
		p := flight.InitialAircraft().Position
		sim.Start(flight.NewGoTo(waypoint(t, p.Lat, p.Lon, targetAlt, 100)))

		sim.Step(time.Second)
		want := math.Copysign(flight.HumidClimbRate, targetAlt-p.Alt)
		assertClose(t, "vertical speed", sim.Aircraft().VerticalSpeed, want)
		assertClose(t, "altitude after one second", sim.Aircraft().Position.Alt, p.Alt+want)

		flyUntilCompleted(t, sim, tick)
		if got := sim.Aircraft().Position.Alt; got != targetAlt {
			t.Errorf("arrived at %v m, want exactly %v", got, targetAlt)
		}
	}
}

func TestWindAndHumidityTogether(t *testing.T) {
	sim := flight.NewSimulation(at(0, 0, 1000), flight.Environment{Wind: true, Humid: true})
	target := waypoint(t, 0, 0.1, 2000, 100) // downwind, 1000 m up
	sim.Start(flight.NewGoTo(target))

	sim.Step(time.Second)
	got := sim.Aircraft()
	assertClose(t, "ground speed", got.GroundSpeed, 100+flight.WindSpeed)
	assertClose(t, "vertical speed", got.VerticalSpeed, flight.HumidClimbRate)

	flyUntilCompleted(t, sim, tick)
	if got := sim.Aircraft().Position; got != target.Position {
		t.Errorf("completed at %+v, want exactly %+v", got, target.Position)
	}
}
