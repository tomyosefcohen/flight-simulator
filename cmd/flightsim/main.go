// Command flightsim runs the flight simulator and serves its HTTP API.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"flightsim/internal/api"
	"flightsim/internal/engine"
	"flightsim/internal/flight"
)

// shutdownTimeout bounds how long in-flight requests may take to finish
// before their connections are closed.
const shutdownTimeout = 5 * time.Second

func main() {
	os.Exit(runCommand(os.Args[1:], os.Stderr))
}

// runCommand runs the simulator as configured by the command-line args and
// returns the process exit code: 0 after a graceful shutdown, 1 on failure,
// and 2 for invalid arguments.
func runCommand(args []string, stderr io.Writer) int {
	cfg, err := parseConfig(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: cfg.logLevel}))

	// The first SIGINT or SIGTERM starts a graceful shutdown. Signal handling
	// is then reset, so a second signal ends the process at once.
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	context.AfterFunc(ctx, stopSignals)

	// Listen before anything reports ready, so a taken port fails up front.
	listener, err := net.Listen("tcp", cfg.addr)
	if err != nil {
		log.Error("cannot listen", "addr", cfg.addr, "error", err)
		return 1
	}
	if err := run(ctx, listener, cfg, log); err != nil {
		log.Error("stopped with an error", "error", err)
		return 1
	}
	log.Info("stopped")
	return 0
}

// run serves the simulator on listener until ctx is cancelled, then shuts
// down in order: /health first, then open streams and the HTTP server, then
// the engine.
func run(ctx context.Context, listener net.Listener, cfg config, log *slog.Logger) error {
	simulator, err := engine.New(engine.Config{
		TickRate:    cfg.tickRate,
		Start:       flight.InitialAircraft(),
		Environment: cfg.env,
		Logger:      log,
	})
	if err != nil {
		return errors.Join(err, listener.Close())
	}

	// The engine's context is not derived from ctx: the engine must keep
	// running until the HTTP server has finished its in-flight requests.
	engineCtx, stopEngine := context.WithCancel(context.Background())
	go simulator.Run(engineCtx)
	defer func() {
		stopEngine()
		<-simulator.Done()
	}()

	handler := api.NewHandler(simulator, log)
	server := newHTTPServer(handler, log)
	server.RegisterOnShutdown(handler.CloseStreams)
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	log.Info("ready", "addr", listener.Addr().String(), "tick_rate_hz", cfg.tickRate,
		"wind", cfg.env.Wind, "humidity", cfg.env.Humid)

	select {
	case <-ctx.Done():
	case err := <-served:
		return fmt.Errorf("HTTP server failed: %w", err)
	}
	log.Info("shutting down", "drain", cfg.drain)
	return shutDownHTTP(server, handler, served, cfg.drain, log)
}

func newHTTPServer(handler http.Handler, log *slog.Logger) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
}

// shutDownHTTP reports shutting_down on /health for the drain period while
// every endpoint keeps working, then stops accepting connections, ends open
// streams (through the hook registered in run) and lets in-flight requests
// finish, closing them if they take over shutdownTimeout.
func shutDownHTTP(server *http.Server, handler *api.Handler, served <-chan error, drain time.Duration, log *slog.Logger) error {
	handler.BeginShutdown()
	time.Sleep(drain)

	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	err := server.Shutdown(ctx)
	if err != nil {
		log.Error("in-flight requests did not finish in time; closing their connections", "error", err)
		if closeErr := server.Close(); closeErr != nil {
			log.Error("closing the HTTP server failed", "error", closeErr)
		}
	}
	<-served // Serve has returned
	log.Info("HTTP server stopped")
	return err
}
