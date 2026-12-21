// Package geo provides the spherical-Earth math the flight model needs.
package geo

import "math"

// EarthRadiusMeters is the mean Earth radius. The Earth is modelled as a sphere.
const EarthRadiusMeters = 6_371_000.0

// Point is a position on the Earth's surface, in decimal degrees.
type Point struct {
	Lat float64
	Lon float64
}

// Distance returns the great-circle distance between a and b in meters.
func Distance(a, b Point) float64 {
	lat1, lat2 := radians(a.Lat), radians(b.Lat)
	dLat := lat2 - lat1
	dLon := radians(b.Lon - a.Lon)

	// Haversine formula: numerically stable for the short distances flown in one tick.
	h := math.Pow(math.Sin(dLat/2), 2) + math.Cos(lat1)*math.Cos(lat2)*math.Pow(math.Sin(dLon/2), 2)
	return 2 * EarthRadiusMeters * math.Asin(math.Sqrt(clamp(h, 0, 1)))
}

// InitialBearing returns the direction, in degrees true within [0, 360), in which
// the great circle from "from" to "to" sets off.
// It is undefined when the points coincide or are antipodal, and from a pole;
// it then returns some valid heading rather than failing.
func InitialBearing(from, to Point) float64 {
	lat1, lat2 := radians(from.Lat), radians(to.Lat)
	dLon := radians(to.Lon - from.Lon)

	y := math.Sin(dLon) * math.Cos(lat2)
	x := math.Cos(lat1)*math.Sin(lat2) - math.Sin(lat1)*math.Cos(lat2)*math.Cos(dLon)
	return NormalizeHeading(degrees(math.Atan2(y, x)))
}

// Destination returns the point reached by travelling distanceMeters along the
// great circle that leaves "from" with the given bearing (degrees true).
func Destination(from Point, bearing, distanceMeters float64) Point {
	lat1, lon1 := radians(from.Lat), radians(from.Lon)
	theta := radians(bearing)
	delta := distanceMeters / EarthRadiusMeters

	sinLat2 := math.Sin(lat1)*math.Cos(delta) + math.Cos(lat1)*math.Sin(delta)*math.Cos(theta)
	lat2 := math.Asin(clamp(sinLat2, -1, 1))
	lon2 := lon1 + math.Atan2(
		math.Sin(theta)*math.Sin(delta)*math.Cos(lat1),
		math.Cos(delta)-math.Sin(lat1)*sinLat2,
	)
	return Point{Lat: degrees(lat2), Lon: NormalizeLongitude(degrees(lon2))}
}

// NormalizeLongitude maps any longitude into [-180, 180).
func NormalizeLongitude(lon float64) float64 {
	return wrap(lon+180, 360) - 180
}

// NormalizeHeading maps any heading into [0, 360).
func NormalizeHeading(deg float64) float64 {
	return wrap(deg, 360)
}

// wrap maps x into [0, period).
func wrap(x, period float64) float64 {
	r := math.Mod(x, period)
	if r < 0 {
		r += period
	}
	// math.Mod of a tiny negative value plus period can round up to period itself.
	if r >= period {
		r = 0
	}
	return r
}

func radians(deg float64) float64 { return deg * math.Pi / 180 }

func degrees(rad float64) float64 { return rad * 180 / math.Pi }

// clamp guards inverse trig functions against arguments that rounding pushed
// just outside their domain, which would otherwise yield NaN.
func clamp(x, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, x))
}
