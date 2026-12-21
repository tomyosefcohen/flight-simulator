package flight

// Environment is the air the aircraft flies through. Its zero value is still
// air, which has no effect on motion. It reaches the movement code only
// through the methods below.
type Environment struct{}

// groundVelocity returns the direction (degrees true) and speed (meters per
// second) the aircraft moves over the ground when it flies on heading at
// airspeed.
func (env Environment) groundVelocity(heading, airspeed float64) (track, groundSpeed float64) {
	return heading, airspeed
}

// climbRate returns the rate, in meters per second, at which the aircraft
// climbs and descends.
func (env Environment) climbRate() float64 {
	return ClimbRate
}
