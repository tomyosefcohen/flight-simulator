package flight_test

import (
	"math"
	"strings"
	"testing"

	"flightsim/internal/flight"
)

func TestNewWaypointAcceptsTheFullValidRange(t *testing.T) {
	valid := []struct{ lat, lon, alt, speed float64 }{
		{-90, -180, 0, 0.001},
		{90, 180, 20_000, 300},
		{0, 0, 0, flight.DefaultSpeed},
	}
	for _, v := range valid {
		wp, err := flight.NewWaypoint(v.lat, v.lon, v.alt, v.speed)
		if err != nil {
			t.Errorf("NewWaypoint(%v) returned error %v", v, err)
			continue
		}
		want := flight.Waypoint{Position: flight.Position{Lat: v.lat, Lon: v.lon, Alt: v.alt}, Speed: v.speed}
		if wp != want {
			t.Errorf("NewWaypoint(%v) = %+v, want %+v", v, wp, want)
		}
	}
}

func TestNewWaypointRejectsOutOfRangeValues(t *testing.T) {
	nan := math.NaN()
	tests := []struct {
		name                  string
		lat, lon, alt, speed  float64
		wantErrorMentionField string
	}{
		{"lat below range", -90.0001, 0, 0, 100, "lat"},
		{"lat above range", 90.0001, 0, 0, 100, "lat"},
		{"lat NaN", nan, 0, 0, 100, "lat"},
		{"lon below range", 0, -180.0001, 0, 100, "lon"},
		{"lon above range", 0, 180.0001, 0, 100, "lon"},
		{"alt below range", 0, 0, -0.1, 100, "alt"},
		{"alt above range", 0, 0, 20_000.1, 100, "alt"},
		{"zero speed", 0, 0, 0, 0, "speed"},
		{"negative speed", 0, 0, 0, -1, "speed"},
		{"speed above range", 0, 0, 0, 300.1, "speed"},
		{"speed infinite", 0, 0, 0, math.Inf(1), "speed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := flight.NewWaypoint(tt.lat, tt.lon, tt.alt, tt.speed)
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !strings.HasPrefix(err.Error(), tt.wantErrorMentionField+":") {
				t.Errorf("error %q does not start with field %q", err, tt.wantErrorMentionField)
			}
		})
	}
}
