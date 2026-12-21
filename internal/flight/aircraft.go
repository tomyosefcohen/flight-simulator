// Package flight models the aircraft and how it flies its commands. It advances
// only when stepped and has no clock or goroutines of its own.
package flight

import "flightsim/internal/geo"

// Position is a point in the air: latitude and longitude in decimal degrees,
// altitude in meters above mean sea level.
type Position struct {
	Lat float64
	Lon float64
	Alt float64
}

func (p Position) surfacePoint() geo.Point {
	return geo.Point{Lat: p.Lat, Lon: p.Lon}
}

// Aircraft is the aircraft's kinematic state.
type Aircraft struct {
	Position      Position
	GroundSpeed   float64 // meters per second over the ground
	VerticalSpeed float64 // meters per second, positive when climbing
	Heading       float64 // degrees true, in [0, 360)
}

// InitialAircraft is the state the simulation starts in: airborne and holding
// position, with no command.
func InitialAircraft() Aircraft {
	return Aircraft{Position: Position{Lat: 32.0, Lon: 34.9, Alt: 1000}}
}
