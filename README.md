# Airborne Flight Simulator — backend

A Go service that simulates one aircraft and lets clients command it over an
HTTP JSON API: fly to a point, follow waypoints (once or in a loop), stop, or
hold. The simulation ticks continuously in its own goroutine; clients read the
latest state with `GET /state` or follow it with `GET /stream` (Server-Sent
Events). Optional wind and humidity change the motion.

It is a backend only: no UI, one aircraft, state in memory and fresh on every
start, standard library only. Every endpoint is specified in the
[API reference](#api-reference) at the end.

| Assignment item | Where |
|---|---|
| Simulation ticking at 10–60 Hz | `Engine.Run`; `-tick-rate`, default 20 |
| State: position, velocity, heading, timestamp | `GET /state` |
| Go to a point until within tolerance; trajectory in order | `POST /command/goto`, `POST /command/trajectory` |
| `GET /state`, `GET /health` | `internal/api` |
| Loop in its own goroutine, channel ingestion, pub/sub, context shutdown, race-free ownership | See [Architecture](#architecture) |
| Bonus: `GET /stream` | Server-Sent Events |
| Bonus: `POST /command/stop`, `/command/hold` | `hold` is an alias of `stop` |
| Bonus: environment effects | Wind and humidity (`-wind`, `-humidity`); terrain not implemented |

## Quick start

Requires Go 1.27.5 or newer.

```bash
go run ./cmd/flightsim          # listens on :8080; Ctrl-C shuts down gracefully
```

```bash
curl -s -X POST localhost:8080/command/goto -d '{"lat": 32.006, "lon": 34.907, "alt": 1100}'
# {"command_id":1,"status":"active"}

curl -s localhost:8080/state     # ten seconds later, from a real run:
# {"lat":32.006,"lon":34.907,"alt":1100,"ground_speed":0,"vertical_speed":0,"heading":44.695315414353175,
#  "timestamp":"2026-12-21T21:04:20.161661Z","command":{"id":1,"type":"goto","status":"completed",
#  "target":{"lat":32.006,"lon":34.907,"alt":1100,"speed":100}}}
```

## Try it

```bash
curl -s localhost:8080/health

# A looping triangle; the second leg at 200 m/s
curl -s -X POST localhost:8080/command/trajectory -d '{
  "waypoints": [
    {"lat": 32.02, "lon": 34.9,  "alt": 1500},
    {"lat": 32.02, "lon": 34.93, "alt": 1500, "speed": 200},
    {"lat": 32.0,  "lon": 34.93, "alt": 1000}
  ],
  "loop": true
}'

curl -sN localhost:8080/stream                        # live; Ctrl-C to stop
curl -s -X POST localhost:8080/command/stop           # or /command/hold
curl -s -X POST localhost:8080/command/goto -d '{"lat": 91, "lon": 0, "alt": 0}'   # 400
```

## Architecture

```mermaid
flowchart TB
    client(["HTTP clients"])

    subgraph api["internal/api: HTTP handlers"]
        commands["POST /command/*"]
        reads["GET /state<br/>GET /health"]
        stream["GET /stream<br/>(SSE)"]
    end

    subgraph engine["internal/engine: one goroutine owns all simulation state"]
        queue[["command channel<br/>capacity 16"]]
        runloop["Run loop<br/>tick, command, subscribe, ctx"]
        latest[("latest snapshot<br/>atomic.Pointer")]
        subs[["channel per subscriber<br/>one slot<br/>latest wins"]]
    end

    model["internal/flight, internal/geo<br/>pure flight model"]

    client --> commands & reads & stream
    commands -- "Submit" --> queue
    queue --> runloop
    runloop -- "publish" --> latest
    runloop -- "publish" --> subs
    runloop -- "Step(dt)" --> model
    reads -. "atomic load" .-> latest
    stream -. "subscribe" .-> subs
```

Packages depend only downward: `cmd/flightsim → api → engine → flight → geo`.

- **Actor model.** The engine is an actor: one goroutine owns all simulation
  state, commands and subscriptions reach it as channel messages, and readers
  see only the snapshots it publishes. `Engine.Run` is one `select` loop over
  the ticker, the command channel, subscribe and unsubscribe requests, and its
  context. It is the only code that touches the simulation, the command IDs
  and the subscriber set, so there are no locks.
- **No false failures.** Once a command is queued, `Engine.Submit` waits for
  the engine's reply without a timeout, so an applied command is never
  reported as failed; a running engine replies once it has handled the
  commands queued ahead of it, and a stopped one closes `done`.
- **Two outputs from one publish.** After every tick and accepted command the
  engine stores an immutable snapshot in an `atomic.Pointer`, which `/state`
  and `/health` load without involving the engine, and offers it to each
  subscriber's one-slot channel, replacing any unread snapshot. The engine
  never blocks on a reader.
- **Graceful shutdown.** On the first SIGINT or SIGTERM: `/health` reports
  `shutting_down`, a 1 s drain lets probes notice, `http.Server.Shutdown`
  ends open streams and gives in-flight requests up to 5 s, and the engine,
  which runs on its own context, stops last. A second signal exits at once.

A command's path:

1. The handler decodes and validates the body. An invalid command gets `400`
   or `413` and never reaches the engine.
2. `Engine.Submit` puts it on the 16-slot command channel, waiting at most 1 s
   for room; otherwise the client gets `503 busy` with `Retry-After: 1`.
3. The `Run` loop takes it in turn, between ticks, assigns the next ID and
   makes it the active command, replacing any previous one.
4. The engine publishes a snapshot (the latest-state pointer and every
   subscriber) and only then replies with the ID.
5. The handler answers `202 {"command_id": …}`. A `GET /state` from then on
   shows this command or a newer one, and every tick steps the simulation and
   publishes again.

```text
cmd/flightsim/
  main.go           startup, wiring, shutdown order
  config.go         flags
internal/api/       HTTP handlers; never touch simulation state
  handler.go        routes; JSON 404 and 405
  commands.go       POST /command/* → engine.Submit
  decode.go         strict JSON decoding with field-named errors
  state.go, health.go, stream.go    the GET endpoints
internal/engine/    the actor
  engine.go         Run loop, Submit, snapshot publication
  subscription.go   channel pub/sub
internal/flight/    flight model; no clock, no goroutines
  simulation.go     Step: pursuit, arrival, waypoints, stop
  command.go        commands, limits, validation
  environment.go    wind and humidity
internal/geo/geo.go great-circle distance, bearing, destination
```

## Flight model and environment

The model is deliberately abstract rather than realistic. Each tick the
aircraft turns instantly toward the current waypoint (pure pursuit) and flies
at the waypoint's speed, along the great circle in still air, while it climbs
or descends toward the waypoint's altitude independently. With no turn radius
the aircraft cannot overshoot, oscillate or circle a target. A step never
passes the target, and a step that would end within 1 m of it, horizontally or
vertically, ends exactly on it, so arrival is exact. A trajectory reaches at
most one waypoint per tick, which bounds a tick's work.

| Quantity | Value |
|---|---|
| Speed | default 100 m/s, maximum 300 |
| Climb and descent | 20 m/s (15 in humid air) |
| Arrival tolerance | 1 m horizontal and 1 m vertical |
| Start | 32.0, 34.9, 1000 m, holding position |
| Earth | sphere, radius 6,371 km |

Both effects are off by default. `-wind` adds a 15 m/s wind from 270° to the
aircraft's velocity, and `-humidity` lowers the climb and descent rate to 15
m/s. At an airspeed of 15 m/s or less, the aircraft may never reach an upwind
target; its command stays active until replaced. Wind does not move an
aircraft that is holding position. Effects live in `environment.go` and reach
the movement code only through `groundVelocity` and `climbRate`, so switching
one on or off leaves the flight logic alone.

## Assumptions and trade-offs

- **One owner instead of a mutex.** With a mutex, every handler could change
  simulation state, and every lock would have to be right. With one owner,
  only the engine can change it. The cost is that simulation work runs one
  step at a time, which is fine because each tick does little.
- **Replacement, not queueing.** A new command takes over at once. `/state`
  shows only the latest command, so once a command is replaced you can't tell
  whether it had finished.
- **Fixed time step.** Each tick advances exactly `1 / tick-rate` seconds, so
  motion is deterministic. If the engine falls behind, ticks are dropped and
  the simulation runs slower than real time instead of jumping.
- **Wind drifts the aircraft.** It aims at the target and gets pushed off the
  straight path. Steering into the wind would hide the effect.
- **Stop and hold are the same.** Both make the aircraft hover where it is.
- **Fixed environment.** Wind and humidity are constants, switched on or off
  by flags.
- **SSE instead of WebSocket.** The stream only sends data from server to
  client, so it doesn't need a two-way connection.

## Configuration

| Flag | Default | Meaning |
|---|---|---|
| `-addr` | `:8080` | Listen address |
| `-tick-rate` | `20` | Ticks per second, 10 to 60 |
| `-drain` | `1s` | How long `/health` reports `shutting_down` before connections are refused |
| `-log-level` | `info` | `debug`, `info`, `warn` or `error`; `debug` adds waypoint and subscriber events |
| `-wind` | off | 15 m/s wind from 270° |
| `-humidity` | off | Climb and descent at 15 m/s instead of 20 |

Logs are structured (`log/slog`) on stderr; the `ready` line shows which
environment effects are on. Exit codes: `0` after a graceful shutdown, `1` on
failure such as a port in use, `2` for invalid flags. To build a binary:
`go build -o flightsim ./cmd/flightsim`.

## Tests

```bash
gofmt -l . && go vet ./... && go test -race ./...
```

The flight model is tested by calling `Step(dt)` directly. Engine and API
tests run in virtual time with `testing/synctest`, so timing is checked
exactly. Cases that timing can't force, such as a reply arriving just as the
engine stops, are tested by calling internal functions directly. Streaming and
graceful shutdown are also tested over real connections.

## API reference

JSON in and out, except `GET /stream`. Latitude and longitude in degrees,
altitude in meters above mean sea level, speeds in m/s, heading in degrees
true, clockwise from north, in [0, 360).

### Commands

`POST /command/goto` flies to a point and holds there:

```json
{"lat": 32.1, "lon": 34.8, "alt": 3000, "speed": 150}
```

| Field | Required | Range |
|---|---|---|
| `lat` | yes | -90 to 90 |
| `lon` | yes | -180 to 180 |
| `alt` | yes | 0 to 20000 |
| `speed` | no, default 100 | over 0, at most 300; airspeed |

`POST /command/trajectory` flies 1 to 1000 waypoints in order; each has the
fields above, and its `speed` applies to the leg toward it. With
`"loop": true` it returns to the first waypoint and repeats until replaced; a
loop needs at least two distinct waypoints.

```json
{"waypoints": [{"lat": 32.1, "lon": 34.8, "alt": 3000, "speed": 150}, {"lat": 32.2, "lon": 34.9, "alt": 2000}], "loop": true}
```

`POST /command/stop` and `POST /command/hold` halt the aircraft where it is
and hover: a climb or descent ends at the current altitude, the heading is
kept, and both speeds become 0; the command completes on the next tick. The
body must be empty or `{}`. They behave identically; `hold` is reported with
its own type.

Every command answers `202 {"command_id": 1, "status": "active"}` and replaces
the active command at once. A missing field and an explicit `0` differ, and a
`null` field counts as missing.

### `GET /state`

```json
{
  "lat": 32.120700180229804, "lon": 34.82067573808001, "alt": 2397,
  "ground_speed": 100, "vertical_speed": -20, "heading": 40.23755900657676,
  "timestamp": "2026-12-21T20:26:28.300821959Z",
  "command": {
    "id": 1, "type": "trajectory", "status": "active",
    "target": {"lat": 32.2, "lon": 34.9, "alt": 2000, "speed": 100},
    "waypoint_index": 1, "waypoint_count": 2, "loop": true
  }
}
```

- `command` is the most recently accepted command, `null` before the first.
  `type` is `goto`, `trajectory`, `stop` or `hold`; `status` is `active` or
  `completed`. `target` is the waypoint being flown to (the last one once
  completed), or for `stop` and `hold` the halt point with speed 0.
  `waypoint_index`, `waypoint_count` and `loop` appear only for trajectories.
- To follow your command: same `id` and `active` means it is being flown,
  `completed` means it arrived, and a greater `id` means it was replaced.
- `heading` is the bearing to the target, kept while over it or holding.
  `ground_speed` and `vertical_speed` (negative when descending) are the
  movement in the last tick divided by its length: the commanded rates while
  flying in still air, different with wind, 0 while holding. On the tick an
  axis is placed on its target, that axis can read up to 1 m per tick above
  its rate (20 m/s at 20 Hz).
- `timestamp` is the UTC wall-clock time the snapshot was produced.

### `GET /health`

```json
{"status": "ready", "last_tick_age_ms": 12, "ticks": 1234, "commands_accepted": 3, "commands_rejected": 1}
```

`ready` (200) means the last tick is under a second old; `stalled` (503) means
it is older; `shutting_down` (503) means shutdown has begun while every other
endpoint still works. `commands_rejected` counts command requests answered
400, 413 or 503.

### `GET /stream`

Server-Sent Events: the current state at once, then one `data:` event per
change (every tick and every accepted command), each the same JSON as
`GET /state`. A slow client skips to the newest state; one that cannot take
an event within 5 s is disconnected. At most 64 streams are open at once, and
all end when the server shuts down.

### Errors

```json
{"error": {"code": "bad_request", "message": "waypoints[1].lat: must be between -90 and 90"}}
```

| Code | HTTP | When |
|---|---|---|
| `bad_request` | 400 | Malformed JSON, trailing data, unknown, missing or mistyped fields, values out of range, an invalid route |
| `body_too_large` | 413 | Body over 256 KiB |
| `not_found` | 404 | No such endpoint |
| `method_not_allowed` | 405 | Wrong method; `Allow` lists the right ones |
| `busy` | 503 | No room in the command queue within 1 s, or 64 streams open; see `Retry-After` |
| `unavailable` | 503 | The simulator has stopped, or the server is shutting down (`/stream`) |

A rejected command is never applied. A client that disconnects after its
command was queued gets no answer, but the command may still be applied.
