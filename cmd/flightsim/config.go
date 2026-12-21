package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"time"

	"flightsim/internal/engine"
	"flightsim/internal/flight"
)

type config struct {
	addr     string
	tickRate int
	drain    time.Duration
	logLevel slog.Level
	env      flight.Environment
}

// parseConfig reads the configuration from command-line args. Usage and
// parse errors are written to output.
func parseConfig(args []string, output io.Writer) (config, error) {
	var cfg config
	fs := flag.NewFlagSet("flightsim", flag.ContinueOnError)
	fs.SetOutput(output)
	fs.StringVar(&cfg.addr, "addr", ":8080", "address to listen on")
	fs.IntVar(&cfg.tickRate, "tick-rate", 20,
		fmt.Sprintf("simulation ticks per second, from %d to %d", engine.MinTickRate, engine.MaxTickRate))
	fs.DurationVar(&cfg.drain, "drain", time.Second,
		"on shutdown, how long /health reports shutting_down before connections are refused")
	fs.TextVar(&cfg.logLevel, "log-level", slog.LevelInfo, "minimum log level: debug, info, warn or error")
	fs.BoolVar(&cfg.env.Wind, "wind", false,
		fmt.Sprintf("add a %g m/s wind from %g degrees to the aircraft's ground track", flight.WindSpeed, flight.WindFrom))
	fs.BoolVar(&cfg.env.Humid, "humidity", false,
		fmt.Sprintf("fly in humid air: climb and descend at %g m/s instead of %g", flight.HumidClimbRate, flight.ClimbRate))

	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	switch {
	case fs.NArg() > 0:
		return config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	case cfg.tickRate < engine.MinTickRate || cfg.tickRate > engine.MaxTickRate:
		return config{}, fmt.Errorf("-tick-rate must be from %d to %d", engine.MinTickRate, engine.MaxTickRate)
	case cfg.drain < 0:
		return config{}, errors.New("-drain must not be negative")
	}
	return cfg, nil
}
