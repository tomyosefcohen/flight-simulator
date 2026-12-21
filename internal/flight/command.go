package flight

import "errors"

// Flight envelope and input limits.
const (
	DefaultSpeed = 100.0    // meters per second, used when a command gives no speed
	MaxSpeed     = 300.0    // meters per second
	ClimbRate    = 20.0     // meters per second, for both climb and descent
	MinAltitude  = 0.0      // meters above mean sea level
	MaxAltitude  = 20_000.0 // meters above mean sea level
)

// Arrival tolerances: a step that would end within them of the target ends
// exactly on it, so arrival is exact and needs no floating-point comparison.
const (
	HorizontalTolerance = 1.0 // meters
	VerticalTolerance   = 1.0 // meters
)

// Waypoint is a validated point to fly to, and the ground speed to fly toward it at.
type Waypoint struct {
	Position Position
	Speed    float64 // meters per second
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
		return Waypoint{}, errors.New("alt: must be between 0 and 20000")
	case !(speed > 0 && speed <= MaxSpeed):
		return Waypoint{}, errors.New("speed: must be greater than 0 and at most 300")
	}
	return Waypoint{Position: Position{Lat: lat, Lon: lon, Alt: alt}, Speed: speed}, nil
}

// Kind names a kind of command, as reported to clients.
type Kind string

const (
	GoTo Kind = "goto"
)

// Command is a validated route for the aircraft to fly. A go-to is a route of one waypoint.
type Command struct {
	kind  Kind
	route []Waypoint
}

// NewGoTo returns a command to fly to target and hold there.
func NewGoTo(target Waypoint) Command {
	return Command{kind: GoTo, route: []Waypoint{target}}
}
