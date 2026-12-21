package flight

import (
	"math"

	"flightsim/internal/geo"
)

// The wind, when on: fixed, from the west.
const (
	WindFrom  = 270.0 // degrees true the wind blows from
	WindSpeed = 15.0  // meters per second
)

// Environment is the air the aircraft flies through. Its zero value is still
// air, which has no effect on motion. Each effect is switched on by its own
// field, and reaches the movement code only through the methods below.
type Environment struct {
	// Wind adds the wind's velocity to the aircraft's own, pushing its ground
	// track downwind. The aircraft keeps aiming at its target.
	Wind bool
}

// groundVelocity returns the direction (degrees true) and speed (meters per
// second) the aircraft moves over the ground when it flies on heading at
// airspeed.
func (env Environment) groundVelocity(heading, airspeed float64) (track, groundSpeed float64) {
	if !env.Wind {
		return heading, airspeed
	}
	east, north := components(heading, airspeed)
	windEast, windNorth := components(WindFrom+180, WindSpeed)
	east, north = east+windEast, north+windNorth
	return geo.NormalizeHeading(math.Atan2(east, north) * 180 / math.Pi), math.Hypot(east, north)
}

// climbRate returns the rate, in meters per second, at which the aircraft
// climbs and descends.
func (env Environment) climbRate() float64 {
	return ClimbRate
}

// components splits a speed in a direction (degrees true) into its east and north parts.
func components(direction, speed float64) (east, north float64) {
	sin, cos := math.Sincos(direction * math.Pi / 180)
	return speed * sin, speed * cos
}
