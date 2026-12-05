# Picture It

## Layout

- `frontend/`: browser JavaScript, styles, images, and HTML templates; tests in
  `frontend/tests/`. Assets are served by the Go backend, not a separate Node server.
- `backend/`: Go server, configuration, and module dependencies; tests in
  `backend/tests/`. The previous Python server is preserved in `backend/legacy/`
  for reference; it uses the old Socket.IO protocol and is not the current server.
- `interstate/`: MicroPython device client and its own `tests/`.
- Root: shared deployment/development files and image `VERSION`.

## Local development

Run Redis (default `localhost:6379`, password `password`), then:

```sh
cd backend
go run ./cmd/server
```

The server listens on http://localhost:8080. From `backend/`, configuration defaults
to `config.yaml` and assets to `../frontend`. Override with `CONFIG_PATH` and
`FRONTEND_DIR`; relative paths are resolved from the process working directory.
Redis settings use `REDIS_HOST`, `REDIS_PORT`, and `REDIS_PASSWORD`.

For live reload, run `air` from the repository root. `.air.toml` watches the
backend and frontend and supplies their paths automatically.

## Drawing and Date & Weather

Draw with a mouse, pen, or touch. The board also supports Tab to focus it,
arrow keys to move a pixel at a time, and Space or Enter to paint. Use the
toolbar chevron to reveal the tool labels. A pointer stroke is previewed
locally and submitted as one pixel patch on release. Strokes on different
pixels merge; on an overlapping pixel, the later server commit wins. Clear
is ordered with strokes and clears the whole manual board.

Date & Weather is a shared mode. It pauses drawing and clear, runs on the
server with no browser open, and restores the exact prior manual picture when
turned off. Set these variables on the **server**, or in an untracked local
`.env` file when using Compose:

| Variable | Default | Purpose |
| --- | --- | --- |
| `WEATHER_API_KEY` | unset | OpenWeather API key; unset shows date/time only |
| `WEATHER_CITY` | `Newark,US` | OpenWeather city query (`City,CountryCode`) |
| `WEATHER_TIMEZONE` | `America/New_York` | IANA timezone for the displayed date and time |

With weather available, the display alternates date/time and Fahrenheit
weather every ten seconds. The server caches successful observations in memory
for ten minutes, retries failed refreshes after one minute, and can show the
last good observation for up to six hours from its fetch. Without usable data
it shows date/time, not a blank frame. The previous browser weather key should
be revoked and replaced if it is still active; removing it from the frontend
does not remove it from Git history.

The browser reconnects and resyncs to the latest board. Offline or interrupted
strokes are not queued or retried; if a connection drops mid-send, the next
snapshot is authoritative.

## Shared GIF playback

Choose **GIF preview** in the sidebar, select a file, adjust Fit/Crop and drag
it into place. **Play on board** uploads it once to `/api/gif` on the same
origin. Serve that endpoint behind the same HTTPS proxy and access controls
as `/ws`. The server accepts up to 4 MiB, 300 frames, 4 million pixels per
frame and 64 million pixels total. Invalid uploads leave the display alone.

Playback continues with the browser closed. A finite GIF holds its last frame;
**Stop GIF** restores the prior drawing. Enabling Date & Weather replaces the
GIF. Playback lives in server memory; restarting restores the saved drawing.

## Isolated tests

```sh
(cd backend && go test -race ./...)
(cd frontend && npm test)
python3 -m unittest discover -s interstate/tests -v
```

Requires Go as specified in `backend/go.mod`, Node.js 22+, Python 3, and OpenSSL
for device TLS tests. No npm or Python packages are needed. Go tests use
loopback HTTP/WebSocket listeners and a mock weather endpoint. The Redis
restart/migration test starts an isolated Redis over a temporary Unix socket;
it uses `redis-server` on PATH (or `REDIS_SERVER_BIN=/path/to/redis-server`),
and skips if the binary is not installed. See `interstate/README.md` for
hardware-specific checks.

## Containers

From the repository root:

```sh
docker compose up --build
```

Compose builds the server with frontend assets and waits for healthy Redis.
Set `REDIS_PASSWORD` to override the development password. Redis data is persisted
in the `redis-data` volume.

Deploy **one Go server instance per Redis board**, as in Compose. Do not run
overlapping old/new instances during upgrades, scale the server horizontally,
or edit the Redis keys externally while it is serving. Update ordering is
local to this process; Redis persists the manual grid and mode together in
`picture-it:board:v2`. Automatic frames and the weather cache are not
persisted. Before upgrading, back up Redis and turn off the legacy automatic
mode; make sure the old display shows the drawing you want to carry over.
If the v2 key is absent, the server imports `picture-it:grid` and
`picture-it:date-weather-enabled` without changing those keys. The old server
used the same grid for manual and automatic frames, so a manual drawing already
overwritten by a legacy automatic frame cannot be recovered by the migration.
Rollback to the old server will not see edits made in v2.

To build only the application image:

```sh
docker build -t picture-it .
```

Running the image directly also requires a reachable Redis instance and the
appropriate `REDIS_*` environment variables. Device files, legacy Python code,
local virtual environments, and test files are excluded from the build context.

## WebSocket compatibility

`/ws` still accepts `{"type":"get_grid"}` and emits compact
`{"type":"color","grid":[...],"enabled":false}` snapshots with 32 rows of
64 RGB triplets. The Interstate panel ignores the extra `enabled` field;
older device clients remain compatible. Updated panel software uses
`/ws?format=rgb888-delta` to request the latest pixels after each render. It
receives a full snapshot on connect, then sparse patches or full snapshots,
whichever is smaller. The raw `rgb888` format remains available for existing
devices. Browser writes use `patch` (a `pixels` list of
`{"x":0,"y":0,"rgb":[255,255,255]}` objects), `clear`, and `dw_toggle`
(with a boolean `enabled`). Old browser tabs must reload; client-supplied
full-grid writes are rejected. The app does not authenticate clients; keep
the existing reverse-proxy access controls if the board is private, and
preserve the public `Host` header so browser WebSocket origins match.

## CI

GitHub Actions runs frontend, backend, and Interstate tests independently on
pushes and pull requests. Once they pass, Docker builds both amd64 and arm64
images. Push events use the self-hosted runner to publish `latest` and the root
`VERSION` tag to GHCR; pull requests only validate the build on a GitHub-hosted
runner. The self-hosted runner needs
Docker/Buildx and permission to configure QEMU.
