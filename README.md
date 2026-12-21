# Airborne Flight Simulator — backend

A Go service that simulates one aircraft and lets clients command it over an
HTTP JSON API: fly to a point, follow waypoints (once or in a loop), stop, or
hold. The simulation ticks continuously in its own goroutine; clients read the
latest state with `GET /state` or follow it with `GET /stream` (Server-Sent
Events). Optional wind and humidity change the motion. Standard library only.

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

More requests are under [Try it](#try-it).

## Architecture

```mermaid
flowchart TB
    client(["HTTP clients"])

    subgraph api["internal/api: HTTP handlers"]
        commands["POST /command/*"]
        reads["GET /state<br/>GET /health"]
        stream["GET /stream<br/>(SSE)"]
    end

    subgraph engine["internal/engine: one goroutine owns all state"]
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
- **Fixed-step ticks.** Each tick advances exactly `1 / tick-rate` seconds
  (default 20 Hz). If the engine falls behind, `time.Ticker` drops ticks and
  the simulation runs slower rather than jumping.
- **Bounded command ingestion.** `Engine.Submit` waits at most 1 s for room in
  the 16-slot channel, then the client gets `503 busy` with `Retry-After: 1`.
  Once queued, it waits for the engine's reply without a timeout, so an applied
  command is never reported as failed; a running engine replies once it has
  handled the commands queued ahead of it, and a stopped one closes `done`.
- **Publish before reply.** On acceptance the engine assigns the next ID,
  makes the command active, publishes, and only then replies `202`. IDs follow
  acceptance order, the latest command wins, and a `GET /state` after the `202`
  shows that command or a newer one.
- **Two outputs from one publish.** After every tick and accepted command the
  engine stores an immutable snapshot in an `atomic.Pointer`, which `/state`
  and `/health` load without involving the engine, and offers it to each
  subscriber's one-slot channel, replacing any unread snapshot. The engine
  never blocks on a reader; a slow stream skips to the newest state.
- **Graceful shutdown.** On the first SIGINT or SIGTERM: `/health` reports
  `shutting_down`, a 1 s drain lets probes notice, `http.Server.Shutdown`
  ends open streams and gives in-flight requests up to 5 s, and the engine,
  which runs on its own context, stops last. A second signal exits at once.
- **Deterministic tests.** Engine and API tests run in virtual time with
  `testing/synctest` (one API test needs a real connection); race-prone
  interleavings, such as a reply arriving as the engine stops, are
  constructed directly.

## Implementation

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

**Flight model.** Deliberately abstract. Each tick the aircraft turns
instantly toward the current waypoint (pure pursuit) and flies at the
waypoint's speed, along the great circle in still air, while climbing or descending toward
its altitude independently. Instant turns mean no turn radius, so the
aircraft cannot overshoot, oscillate or circle a target. A step never passes
the target, and a step that would leave the aircraft within 1 m of it,
horizontally or vertically, ends exactly on it, so arrival is exact equality.
A trajectory reaches at most one waypoint per tick, which bounds a tick's work.

| Quantity | Value |
|---|---|
| Speed | default 100 m/s, maximum 300 |
| Climb and descent | 20 m/s (15 in humid air) |
| Arrival tolerance | 1 m horizontal and 1 m vertical |
| Start | 32.0, 34.9, 1000 m, holding position |
| Earth | sphere, radius 6,371 km |

**Environment.** Off by default; with both effects off, motion is unchanged.
`-wind` adds a 15 m/s wind from 270° to the aircraft's velocity, so the path
bends downwind while the aircraft keeps aiming at the target: 115 m/s over the
ground with a tailwind, 85 with a headwind, at an airspeed of 100. Each step
stops at the point on its track closest to the target, so arrival stays exact,
and every step gets closer as long as the airspeed exceeds 15 m/s. A slower
aircraft can be blown away from an upwind target; its command stays active
until replaced. Wind does not move an aircraft that is holding position.
`-humidity` lowers the climb and descent rate to 15 m/s. Effects live in
`environment.go` and reach the movement code only through `groundVelocity`
and `climbRate`, so switching one on or off leaves the flight logic alone.

## Verification

```bash
go build ./... && go vet ./... && go test ./... && go test -race ./... && go test -cover ./...
```

On Go 1.27.5 (darwin/arm64), the build, `go vet` and `gofmt -l .` are clean,
and all 108 test functions (216 runs including subtests) pass, with and
without the race detector. Coverage: `flight` and `geo` 100%, `api` 97.3%,
`engine` 96.7%, `cmd/flightsim` 72.1%; the last is exercised by an end-to-end
test that runs the service on a real port through a command, a stream and a
graceful shutdown, but `main` and the port-in-use exit are untested.

The flight model is tested by calling `Step(dt)` directly, including hour-long
steps and arrival from eight directions in wind. Engine tests cover the tick
rate, 50 concurrent submitters receiving unique, ordered IDs, `busy` after
exactly 1 s, and slow subscribers. API tests cover every status code and
decoding rule. Two tests use real time: a stream outliving short server
timeouts, and the full service shutting down with no goroutine left behind.

## Code structure

In reading order, from wiring down to geometry:

```text
cmd/flightsim/
  main.go           startup, wiring, shutdown order
  config.go         flags
internal/api/       HTTP layer; never touches simulation state
  handler.go        routes; JSON 404 and 405
  commands.go       POST /command/* → engine.Submit
  state.go          GET /state
  health.go         GET /health
  stream.go         GET /stream: SSE, per-write deadline, stream cap
  decode.go         strict JSON decoding with field-named errors
  respond.go        error format
internal/engine/    the goroutine that owns the simulation
  engine.go         Run loop, Submit, snapshot publication
  subscription.go   channel pub/sub
internal/flight/    flight model; no clock, no goroutines
  simulation.go     Step: pursuit, arrival, waypoints, stop
  command.go        limits, validation, command types
  environment.go    wind and humidity
  aircraft.go       aircraft state
internal/geo/
  geo.go            great-circle distance, bearing, destination
```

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
kept, and both speeds become 0; the command completes on the next tick.
The body must be empty or `{}`. They behave
identically; `hold` is reported with its own type.

Every command answers `202 {"command_id": 1, "status": "active"}` and replaces
the active command at once; commands never wait for the previous one to
finish. A missing field and an
explicit `0` differ, and a `null` field counts as missing.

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
  flying in still air, different with wind, 0 while holding. On the tick an axis is placed on its
  target, that axis can read up to 1 m per tick above its rate (20 m/s at
  20 Hz).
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

### Try it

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

## Assumptions and trade-offs

- **One owner instead of a mutex.** With a lock shared by the loop and the
  handlers, handlers would change simulation state and a slow reader could
  stall a tick. The cost is that all simulation work is serialized, which
  is fine because each tick does a small, bounded amount.
- **Abstract motion.** Instant turns and speed changes, and hovering when idle,
  are what make overshoot and orbiting impossible; they are not realistic.
- **Replacement, not queueing.** A new command takes over at once, and
  `/state` shows only the latest one: a command that completed and was then
  replaced before you looked appears only as replaced.
- **Stop and hold are the same.** The aircraft already hovers when idle, so
  holding position needs no holding pattern.
- **Fixed time step.** Deterministic motion at the cost of falling behind wall
  time if ticks are dropped; timestamps stay wall-clock.
- **One waypoint per tick.** Distance left over after reaching a waypoint is
  not carried to the next leg, which costs at most one tick per waypoint.
- **Fixed environment.** Wind and humidity are constants switched on or off;
  the wind is uniform, with no gusts or change with altitude, and the
  environment is not reported by `/health`.
- **Wind drifts the aircraft.** It aims at the target and gets pushed off
  the straight path, so the wind's effect is visible. Steering into the
  wind would hide it.
- **No terrain.** It would change which commands are valid and need a rule
  for ground rising faster than the aircraft can climb: the most code for
  the least clarity of the assignment's three suggested effects.
- **Poles.** Exactly on a pole the heading is meaningless; flights to, from
  and over the poles still arrive.
- **Scope.** One aircraft, in memory, fresh on every start. A UI and
  WebSocket streaming are not implemented.
