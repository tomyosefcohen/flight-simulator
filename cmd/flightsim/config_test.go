package main

import (
	"errors"
	"flag"
	"io"
	"log/slog"
	"testing"
	"time"

	"flightsim/internal/flight"
)

func TestParseConfigDefaults(t *testing.T) {
	cfg, err := parseConfig(nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := config{addr: ":8080", tickRate: 20, drain: time.Second, logLevel: slog.LevelInfo}
	if cfg != want {
		t.Errorf("defaults = %+v, want %+v", cfg, want)
	}
}

func TestParseConfigReadsEveryFlag(t *testing.T) {
	cfg, err := parseConfig([]string{
		"-addr", "127.0.0.1:9000", "-tick-rate", "60", "-drain", "0s", "-log-level", "debug", "-wind", "-humidity",
	}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := config{
		addr: "127.0.0.1:9000", tickRate: 60, drain: 0, logLevel: slog.LevelDebug,
		env: flight.Environment{Wind: true, Humid: true},
	}
	if cfg != want {
		t.Errorf("config = %+v, want %+v", cfg, want)
	}
}

func TestParseConfigRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]string{
		{"-tick-rate", "9"},
		{"-tick-rate", "61"},
		{"-tick-rate", "fast"},
		{"-drain", "-1s"},
		{"-log-level", "loud"},
		{"-wind=strong"},
		{"-unknown"},
		{"extra"},
	} {
		if _, err := parseConfig(args, io.Discard); err == nil {
			t.Errorf("parseConfig(%q): expected an error", args)
		}
	}
}

func TestParseConfigReportsHelpRequests(t *testing.T) {
	if _, err := parseConfig([]string{"-h"}, io.Discard); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("parseConfig(-h) = %v, want flag.ErrHelp", err)
	}
}

func TestRunCommandExitCodesForArguments(t *testing.T) {
	if code := runCommand([]string{"-tick-rate", "100"}, io.Discard); code != 2 {
		t.Errorf("invalid arguments: exit code %d, want 2", code)
	}
	if code := runCommand([]string{"-h"}, io.Discard); code != 0 {
		t.Errorf("-h: exit code %d, want 0", code)
	}
}
