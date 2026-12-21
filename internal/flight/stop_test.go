package flight_test

import (
	"testing"
	"time"

	"flightsim/internal/flight"
)

func TestStopHaltsWhereTheAircraftIsAndCompletesOnTheNextStep(t *testing.T) {
	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	sim.Start(flight.NewGoTo(waypoint(t, 33, 35, 3000, 250)))
	for range 10 {
		sim.Step(tick)
	}
	before := sim.Aircraft()

	sim.Start(flight.NewStop())
	if event := sim.Step(tick); event != flight.CommandCompleted {
		t.Fatalf("event %v, want CommandCompleted on the first step", event)
	}

	got := sim.Aircraft()
	want := flight.Aircraft{Position: before.Position, Heading: before.Heading}
	if got != want {
		t.Errorf("aircraft after stop = %+v, want %+v: halted, speeds 0, heading kept", got, want)
	}
	progress, _ := sim.Progress()
	wantProgress := flight.Progress{
		Kind: flight.Stop, Target: flight.Waypoint{Position: before.Position}, WaypointCount: 1, Completed: true,
	}
	if progress != wantProgress {
		t.Errorf("Progress() = %+v, want %+v", progress, wantProgress)
	}

	for range 100 {
		sim.Step(tick)
	}
	if got := sim.Aircraft(); got != want {
		t.Errorf("aircraft moved after stopping: %+v", got)
	}
}

func TestStopEndsAClimbAtTheCurrentAltitude(t *testing.T) {
	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{}) // at 1000 m
	p := flight.InitialAircraft().Position
	sim.Start(flight.NewGoTo(waypoint(t, p.Lat, p.Lon, 2000, 100)))
	sim.Step(time.Second) // climbs to 1020 m

	sim.Start(flight.NewStop())
	sim.Step(time.Second)

	if got := sim.Aircraft(); got.Position.Alt != 1000+flight.ClimbRate || got.VerticalSpeed != 0 {
		t.Errorf("altitude %v at %v m/s, want level at %v", got.Position.Alt, got.VerticalSpeed, 1000+flight.ClimbRate)
	}
}

func TestStopWhileIdleOrCompletedCompletesWithoutMoving(t *testing.T) {
	sim := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	idle := sim.Aircraft()
	sim.Start(flight.NewStop())
	if event := sim.Step(tick); event != flight.CommandCompleted || sim.Aircraft() != idle {
		t.Fatalf("stop while idle: event %v, aircraft %+v; want completed at %+v", event, sim.Aircraft(), idle)
	}

	sim.Start(flight.NewStop()) // a stop after a completed stop
	if event := sim.Step(tick); event != flight.CommandCompleted || sim.Aircraft() != idle {
		t.Errorf("second stop: event %v, aircraft %+v; want completed at %+v", event, sim.Aircraft(), idle)
	}
}

func TestHoldBehavesExactlyLikeStop(t *testing.T) {
	stopped := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	held := flight.NewSimulation(flight.InitialAircraft(), flight.Environment{})
	for _, sim := range []*flight.Simulation{stopped, held} {
		sim.Start(flight.NewGoTo(waypoint(t, 33, 35, 3000, 250)))
		for range 10 {
			sim.Step(tick)
		}
	}

	stopped.Start(flight.NewStop())
	held.Start(flight.NewHold())
	for step := range 5 {
		stopEvent, holdEvent := stopped.Step(tick), held.Step(tick)
		if stopEvent != holdEvent || stopped.Aircraft() != held.Aircraft() {
			t.Fatalf("step %d: hold (%v, %+v) differs from stop (%v, %+v)",
				step, holdEvent, held.Aircraft(), stopEvent, stopped.Aircraft())
		}
	}

	stopProgress, _ := stopped.Progress()
	holdProgress, _ := held.Progress()
	if holdProgress.Kind != flight.Hold {
		t.Errorf("hold reported as %q, want %q", holdProgress.Kind, flight.Hold)
	}
	holdProgress.Kind = flight.Stop
	if holdProgress != stopProgress {
		t.Errorf("hold progress %+v differs from stop progress %+v beyond its kind", holdProgress, stopProgress)
	}
}
