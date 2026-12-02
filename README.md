# Picture It

## Layout

- `frontend/`: browser JavaScript, styles, images, and HTML templates; tests in
  `frontend/tests/`. Assets are served by the Go backend, not a separate Node server.
- `backend/`: Go server, configuration, and module dependencies; tests in
  `backend/tests/`. The previous Python server is preserved in `backend/legacy/`
  for reference; it uses the old Socket.IO protocol and is not the current server.
- `interstate/`: unchanged MicroPython device client and its own `tests/`.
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

## Isolated tests

```sh
(cd backend && go test -race ./...)
(cd frontend && npm test)
python3 -m unittest discover -s interstate/tests -v
```

Requires Go as specified in `backend/go.mod`, Node.js 22+, Python 3, and OpenSSL
for device TLS tests. No npm packages or Python packages are needed for these
tests. Backend HTTP tests use temporary frontend fixtures and need no Redis.
See `interstate/README.md` for hardware-specific checks.

## Containers

From the repository root:

```sh
docker compose up --build
```

Compose builds the server with frontend assets and waits for healthy Redis.
Set `REDIS_PASSWORD` to override the development password. Redis data is persisted
in the `redis-data` volume.

To build only the application image:

```sh
docker build -t picture-it .
```

Running the image directly also requires a reachable Redis instance and the
appropriate `REDIS_*` environment variables. Device files, legacy Python code,
local virtual environments, and test files are excluded from the build context.

## CI

GitHub Actions runs frontend, backend, and Interstate tests independently on
pushes and pull requests. Once they pass, Docker builds both amd64 and arm64
images. Push events use the self-hosted runner to publish `latest` and the root
`VERSION` tag to GHCR; pull requests only validate the build on a GitHub-hosted
runner. The self-hosted runner needs
Docker/Buildx and permission to configure QEMU.
