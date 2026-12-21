package geo

import (
	"math"
	"testing"
)

// metersPerDegree is the length of one degree of a great circle.
const metersPerDegree = EarthRadiusMeters * math.Pi / 180

func TestDistance(t *testing.T) {
	tests := []struct {
		name string
		a, b Point
		want float64
	}{
		{"same point", Point{32, 34.9}, Point{32, 34.9}, 0},
		{"one degree of latitude", Point{0, 0}, Point{1, 0}, metersPerDegree},
		{"one degree of longitude on the equator", Point{0, 0}, Point{0, 1}, metersPerDegree},
		{"quarter of the equator", Point{0, 0}, Point{0, 90}, 90 * metersPerDegree},
		{"pole to equator", Point{90, 0}, Point{0, 123}, 90 * metersPerDegree},
		{"across the antimeridian", Point{0, 179.5}, Point{0, -179.5}, metersPerDegree},
		{"antipodal points", Point{0, 0}, Point{0, 180}, 180 * metersPerDegree},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Distance(tt.a, tt.b); math.Abs(got-tt.want) > 1e-6 {
				t.Errorf("Distance(%v, %v) = %.9f, want %.9f", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestInitialBearing(t *testing.T) {
	tests := []struct {
		name     string
		from, to Point
		want     float64
	}{
		{"north", Point{0, 0}, Point{1, 0}, 0},
		{"east", Point{0, 0}, Point{0, 1}, 90},
		{"south", Point{0, 0}, Point{-1, 0}, 180},
		{"west", Point{0, 0}, Point{0, -1}, 270},
		{"east across the antimeridian", Point{0, 179.5}, Point{0, -179.5}, 90},
		{"west across the antimeridian", Point{0, -179.5}, Point{0, 179.5}, 270},
		{"toward the north pole", Point{45, 10}, Point{90, 0}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := InitialBearing(tt.from, tt.to); !anglesClose(got, tt.want, 1e-9) {
				t.Errorf("InitialBearing(%v, %v) = %.12f, want %v", tt.from, tt.to, got, tt.want)
			}
		})
	}
}

func TestInitialBearingIsAlwaysAValidHeading(t *testing.T) {
	degenerate := []struct{ from, to Point }{
		{Point{10, 10}, Point{10, 10}}, // same point
		{Point{0, 0}, Point{0, 180}},   // antipodal
		{Point{90, 0}, Point{0, 45}},   // from the north pole
		{Point{-90, 0}, Point{0, 45}},  // from the south pole
	}
	for _, d := range degenerate {
		got := InitialBearing(d.from, d.to)
		if math.IsNaN(got) || got < 0 || got >= 360 {
			t.Errorf("InitialBearing(%v, %v) = %v, want a heading in [0, 360)", d.from, d.to, got)
		}
	}
}

func TestDestinationTravelsTheRequestedDistanceAndDirection(t *testing.T) {
	starts := []Point{{0, 0}, {32, 34.9}, {-45, -120}, {89.9, 10}, {0, 179.99}}
	bearings := []float64{0, 45, 90, 135, 180, 270, 359}
	distances := []float64{0.5, 30, 10_000}

	for _, from := range starts {
		for _, bearing := range bearings {
			for _, d := range distances {
				to := Destination(from, bearing, d)
				// Allow one part per billion: rounding grows with distance.
				if got := Distance(from, to); math.Abs(got-d) > 1e-6+d*1e-9 {
					t.Errorf("from %v bearing %v: travelled %.9f m, want %v", from, bearing, got, d)
				}
				if to.Lon < -180 || to.Lon >= 180 {
					t.Errorf("from %v bearing %v: longitude %v not normalized", from, bearing, to.Lon)
				}
			}
		}
	}
}

func TestDestinationCrossesTheAntimeridian(t *testing.T) {
	to := Destination(Point{0, 179.9995}, 90, 2*0.0005*metersPerDegree)
	if math.Abs(to.Lon-(-179.9995)) > 1e-9 || math.Abs(to.Lat) > 1e-9 {
		t.Errorf("Destination = %v, want {0 -179.9995}", to)
	}
}

func TestDestinationOverThePole(t *testing.T) {
	to := Destination(Point{89, 0}, 0, 2*metersPerDegree)
	if math.Abs(to.Lat-89) > 1e-9 || math.Abs(to.Lon-(-180)) > 1e-9 {
		t.Errorf("Destination = %v, want {89 -180}", to)
	}
}

func TestNormalizeLongitude(t *testing.T) {
	tests := []struct{ in, want float64 }{
		{0, 0}, {179.5, 179.5}, {180, -180}, {-180, -180}, {181, -179}, {-181, 179}, {540, -180}, {-1e-9, -1e-9},
	}
	for _, tt := range tests {
		if got := NormalizeLongitude(tt.in); math.Abs(got-tt.want) > 1e-12 {
			t.Errorf("NormalizeLongitude(%v) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestNormalizeHeading(t *testing.T) {
	tests := []struct{ in, want float64 }{
		{0, 0}, {359.5, 359.5}, {360, 0}, {-90, 270}, {720.5, 0.5}, {-1e-18, 0},
	}
	for _, tt := range tests {
		if got := NormalizeHeading(tt.in); got != tt.want {
			t.Errorf("NormalizeHeading(%v) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func anglesClose(a, b, tolerance float64) bool {
	diff := math.Abs(math.Mod(a-b+540, 360) - 180)
	return diff <= tolerance
}
