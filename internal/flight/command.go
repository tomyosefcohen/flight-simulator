package flight

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"flightsim/internal/geo"
)

// Flight envelope and input limits.
const (
	DefaultSpeed = 100.0    // meters per second, used when a command gives no speed
	MaxSpeed     = 300.0    // meters per second
	ClimbRate    = 20.0     // meters per second, for both climb and descent, in dry air (see HumidClimbRate)
	MinAltitude  = 0.0      // meters above mean sea level
	MaxAltitude  = 20_000.0 // meters above mean sea level
)

// Arrival tolerances: a step that would end within them of the target ends
// exactly on it, so arrival can be checked with exact equality.
const (
	HorizontalTolerance = 1.0 // meters
	VerticalTolerance   = 1.0 // meters
)

// Waypoint is a validated point to fly to, and the airspeed to fly toward it at.
type Waypoint struct {
	Position Position
	Speed    float64 // meters per second through the air; over the ground too, in still air
}

// NewWaypoint returns a waypoint, or an error naming the first field that is out of range.
func NewWaypoint(lat, lon, alt, speed float64) (Waypoint, error) {
	// Each check is written so that NaN fails it.
	switch {
	case !(lat >= -90 && lat <= 90):
		return Waypoint{}, errors.New("lat: must be between -90 and 90")
	case !(lon >= -180 && lon <= 180):
		return Waypoint{}, errors.New("lon: must be between -180 and 180")
	case !(alt >= MinAltitude && alt <= MaxAltitude):
		return Waypoint{}, fmt.Errorf("alt: must be between %g and %g", MinAltitude, MaxAltitude)
	case !(speed > 0 && speed <= MaxSpeed):
		return Waypoint{}, fmt.Errorf("speed: must be greater than 0 and at most %g", MaxSpeed)
	}
	return Waypoint{Position: Position{Lat: lat, Lon: lon, Alt: alt}, Speed: speed}, nil
}

// Kind names a kind of command, as reported to clients.
type Kind string

const (
	GoTo       Kind = "goto"
	Trajectory Kind = "trajectory"
	Stop       Kind = "stop"
	Hold       Kind = "hold"
)

// Command is a validated route for the aircraft to fly. A go-to is a route of
// one waypoint; a stop is a route to wherever the aircraft is when it starts.
type Command struct {
	kind        Kind
	route       []Waypoint
	loop        bool
	haltInPlace bool // the route is set when the command starts: the aircraft's position then
}

// NewGoTo returns a command to fly to target and hold there.
func NewGoTo(target Waypoint) Command {
	return Command{kind: GoTo, route: []Waypoint{target}}
}

// NewStop returns a command to halt where the aircraft is when the command
// starts and hover there. It completes on its first step.
func NewStop() Command {
	return Command{kind: Stop, haltInPlace: true}
}

// NewHold returns a command that behaves exactly like NewStop; only its kind differs.
func NewHold() Command {
	return Command{kind: Hold, haltInPlace: true}
}

// NewTrajectory returns a command to fly route in order. Without loop it
// completes at the last waypoint; with loop it flies on from the last waypoint
// to the first and repeats until replaced.
func NewTrajectory(route []Waypoint, loop bool) (Command, error) {
	if len(route) == 0 {
		return Command{}, errors.New("waypoints: must not be empty")
	}
	if loop && !hasTwoDistinctPlaces(route) {
		return Command{}, errors.New("loop: needs at least two distinct waypoints")
	}
	return Command{kind: Trajectory, route: slices.Clone(route), loop: loop}, nil
}

// hasTwoDistinctPlaces reports whether any waypoint lies beyond arrival
// tolerance of the first. A looping route without two distinct places could
// never make progress: it would "reach" a waypoint on every step forever.
func hasTwoDistinctPlaces(route []Waypoint) bool {
	first := route[0].Position
	for _, wp := range route[1:] {
		if !withinTolerance(first, wp.Position) {
			return true
		}
	}
	return false
}

func withinTolerance(a, b Position) bool {
	return geo.Distance(a.surfacePoint(), b.surfacePoint()) <= HorizontalTolerance &&
		math.Abs(a.Alt-b.Alt) <= VerticalTolerance
}
