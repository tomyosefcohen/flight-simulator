package flight

import (
	"math"
	"time"

	"flightsim/internal/geo"
)

// Simulation is the aircraft, the air it flies through, and the command it is flying.
// It is not safe for concurrent use: exactly one owner may use it.
type Simulation struct {
	aircraft  Aircraft
	env       Environment
	command   *Command // nil until the first command
	next      int      // index in command.route of the waypoint being flown to
	completed bool
}

// NewSimulation returns a simulation of an aircraft in the given state,
// flying through env, with no command.
func NewSimulation(start Aircraft, env Environment) *Simulation {
	return &Simulation{aircraft: start, env: env}
}

// Aircraft returns the aircraft's current state.
func (s *Simulation) Aircraft() Aircraft {
	return s.aircraft
}

// Start makes cmd the active command, abandoning any previous one.
// The aircraft turns toward cmd's first waypoint on the next Step; a stop or
// hold halts it where it is now.
func (s *Simulation) Start(cmd Command) {
	if cmd.haltInPlace {
		// Speed 0: there is nowhere to fly, and none is reported as flown.
		cmd.route = []Waypoint{{Position: s.aircraft.Position}}
	}
	s.command = &cmd
	s.next = 0
	s.completed = false
}

// Progress describes how far the aircraft is through its most recent command.
type Progress struct {
	Kind          Kind
	Target        Waypoint // the waypoint being flown to; once completed, the last one reached
	WaypointIndex int
	WaypointCount int
	Loop          bool
	Completed     bool
}

// Progress reports the most recent command's progress; ok is false before the first command.
func (s *Simulation) Progress() (progress Progress, ok bool) {
	if s.command == nil {
		return Progress{}, false
	}
	return Progress{
		Kind:          s.command.kind,
		Target:        s.command.route[s.next],
		WaypointIndex: s.next,
		WaypointCount: len(s.command.route),
		Loop:          s.command.loop,
		Completed:     s.completed,
	}, true
}

// Event is something notable that happened during a Step.
type Event int

const (
	NoEvent          Event = iota
	WaypointReached        // a waypoint was reached and the next one (the first, when looping) became the target
	CommandCompleted       // the final waypoint of a non-looping command was reached; the aircraft now holds there
)

// Step advances the simulation by dt, which must be positive; a non-positive
// dt changes nothing. With no command, or once the command is complete, the
// aircraft holds position.
//
// Each step does a bounded amount of work: it flies toward one waypoint and
// reaches at most one, so it produces at most one event. Distance left over
// after reaching a waypoint is not carried on to the next one.
func (s *Simulation) Step(dt time.Duration) Event {
	if s.command == nil || s.completed || dt <= 0 {
		return NoEvent
	}

	target := s.command.route[s.next]
	s.aircraft = flyToward(s.aircraft, target, s.env, dt.Seconds())

	// flyToward places the aircraft exactly on the target once it is within tolerance.
	if s.aircraft.Position != target.Position {
		return NoEvent
	}
	return s.advance()
}

// advance moves on from the waypoint just reached.
func (s *Simulation) advance() Event {
	switch {
	case s.next < len(s.command.route)-1:
		s.next++
		return WaypointReached
	case s.command.loop:
		s.next = 0
		return WaypointReached
	}
	s.completed = true
	s.aircraft.GroundSpeed = 0
	s.aircraft.VerticalSpeed = 0
	return CommandCompleted
}

// flyToward moves the aircraft toward target for the given number of seconds.
//
// Heading and airspeed change instantly (the flight model is deliberately
// abstract): each step the aircraft re-aims at the target. Horizontal and
// vertical motion are independent, and each stops exactly at the target
// instead of passing it, so the aircraft can neither overshoot nor
// oscillate, and with no turn radius it cannot orbit. Over the target, it
// holds there, keeping its heading, while any climb or descent finishes.
func flyToward(a Aircraft, target Waypoint, env Environment, seconds float64) Aircraft {
	from := a.Position.surfacePoint()
	to := target.Position.surfacePoint()
	distance := geo.Distance(from, to)

	if distance <= HorizontalTolerance {
		a.Position.Lat, a.Position.Lon = to.Lat, to.Lon
		a.GroundSpeed = distance / seconds
	} else {
		a.Heading = geo.InitialBearing(from, to)
		var next geo.Point
		next, a.GroundSpeed = moveOverGround(from, to, distance, a.Heading, target.Speed, env, seconds)
		a.Position.Lat, a.Position.Lon = next.Lat, next.Lon
	}

	a.Position.Alt, a.VerticalSpeed = climbToward(a.Position.Alt, target.Position.Alt, env.climbRate(), seconds)
	return a
}

// moveOverGround moves an aircraft that flies at airspeed on heading aim
// toward "to", distance meters away, for the given number of seconds. It
// returns where the aircraft ends up and its speed over the ground.
//
// The aircraft moves along its ground track (aim, plus any drift from the
// environment) but never past the point on it closest to the target, so it
// cannot overshoot. A move that would end within tolerance of the target ends
// exactly on it, so rounding never leaves a sliver of distance for an extra step.
// While the ground track is within 90 degrees of the aim, which holds whenever
// the airspeed exceeds the wind speed, every move strictly shrinks the distance.
// The geometry is worked out in the flat plane at the aircraft's position.
func moveOverGround(from, to geo.Point, distance, aim, airspeed float64, env Environment, seconds float64) (geo.Point, float64) {
	track, groundSpeed := env.groundVelocity(aim, airspeed)
	travel := groundSpeed * seconds

	offTrack := (track - aim) * math.Pi / 180
	if closest := distance * math.Cos(offTrack); closest > 0 && closest < travel {
		travel = closest
		groundSpeed = travel / seconds
	}

	remaining := math.Hypot(distance-travel*math.Cos(offTrack), travel*math.Sin(offTrack))
	if remaining <= HorizontalTolerance {
		return to, distance / seconds
	}
	return geo.Destination(from, track, travel), groundSpeed
}

// climbToward returns the altitude after climbing or descending toward
// targetAlt at rate for the given number of seconds, and the vertical speed flown.
func climbToward(alt, targetAlt, rate, seconds float64) (newAlt, verticalSpeed float64) {
	remaining := targetAlt - alt
	maxChange := rate * seconds
	if math.Abs(remaining) <= maxChange+VerticalTolerance {
		return targetAlt, remaining / seconds
	}
	return alt + math.Copysign(maxChange, remaining), math.Copysign(rate, remaining)
}
