# Interstate 75 client

MicroPython power-on client for Picture It's RGB grid WebSocket protocol.
Cloudflare-specific credentials live in configuration, not the client code.

## Current state

- Runtime modules, current Wi-Fi/device credentials, the CA, and `main.py` are
  installed. **Automatic startup is enabled.** Startup was verified after a
  friendly-REPL soft reset. After power-cycling, the user initially reported
  missing updates, then confirmed operation resumed; the cause was not diagnosed.
  Wi-Fi-loss recovery still needs an explicit test.
- `config.py` uses `wss://picture-it.michaellutz.org/ws`; the physical panel
  resolution is confirmed as 64x32. The user confirmed correct live display
  output after the color-bar tests.
- `certs/root.der` contains GTS Root R4, validated against the public endpoint
  from the development host. The board also established a verified TLS connection
  and authenticated through Cloudflare Access using its provisioned service token.
- All runtime modules compiled on the board. Framing, handshake, full-grid JSON,
  and offscreen RGB888 smoke checks passed through a temporary `mpremote mount`.
- Host tests exercise verified TLS, rejection of untrusted/expired/future/wrong-host
  certificates, authenticated upgrade, frame fragmentation, and grid validation.
  The real board has now connected through Cloudflare with verified TLS,
  received live grid updates, and passed 65-second heartbeat tests. The original
  blank-panel issue was resolved by moving the ribbon to the panel's INPUT.
  The user confirmed both color-bar renderers and live app updates work.
  One NTP attempt failed after reconnecting power; retrying succeeded. The client
  retries clock/network failures without disabling certificate verification.
  The app's light-colored empty background currently lights the entire panel;
  changing empty pixels to black is an app-side follow-up, not a renderer filter.

## Local files and original backup

```text
main.py                 power-on entry point (install LAST)
config.py               public URL, CA path, panel, and retry/limit settings
secrets.example.py      placeholder credentials; copy to ignored secrets.py
client.py               lifecycle, heartbeat, and reconnects
wifi.py                 station Wi-Fi and clock synchronization
transport.py            verified WSS, custom headers, bounded RFC 6455 framing
protocol.py             configuration and RGB grid validation
display.py              panel rendering and onboard status LED
certs/                  explicit public root CA and provenance
tests/                  host unit/integration tests
board-backup-original/  full original filesystem, INCLUDING OLD SECRETS
```

`board-backup-original/` is ignored by Git and restricted to the current user.
It includes the old `secrets.py`; do not publish it, include it in a container
build, or use `git add -f`. It is a local recovery copy, not an off-machine backup.
Keep an additional protected copy if these original files matter.
All 23 original files were verified against board SHA-256 checksums without
displaying credential contents. The root `.dockerignore` excludes `interstate/`
entirely because the application Dockerfile otherwise copies the whole project.

**Never recursively upload the entire `interstate/` directory.** It contains a
credential-bearing backup, documentation, host tests, and placeholder settings.
Use the explicit runtime file list below. Similarly, do not print `secrets.py`
or put credential values in shell commands that will be retained in history.

## Configure locally

Run commands below from the project root unless noted otherwise.

1. Confirm panel dimensions, orientation, panel type and color order in `config.py`.
   The frontend currently sends 64x32 row-major grids. The initial brightness cap
   scales RGB values to 20%; it is not a guarantee about electrical current.
2. `WS_URL` is set to `wss://picture-it.michaellutz.org/ws`. The endpoint must
   upgrade directly: redirects are not followed with credentials.
3. Create the ignored credential file, restrict permissions, and edit it locally:

   ```sh
   cp -n interstate/secrets.example.py interstate/secrets.py
   chmod 600 interstate/secrets.py
   ```

   Set current 2.4 GHz Wi-Fi credentials and `AUTH_HEADERS`. Do not reuse old Wi-Fi
   credentials merely because the original backup has them.
4. Create a device-specific Cloudflare Access service token. Assign it to a
   **Service Auth** policy, separate from your browser email Allow policy. Set
   `CF-Access-Client-Id` and `CF-Access-Client-Secret` in `AUTH_HEADERS`.
5. The endpoint's public root is included as `interstate/certs/root.der`; see
   `certs/README.md` for provenance and replacement. Device certificate
   verification remains mandatory. NTP normally initializes
   the clock before TLS; a failed time sync can use an already plausible RTC,
   but never causes verification to be disabled.

The tunnel's origin remains HTTP to the Kubernetes service; no separate WS
tunnel route is needed. Verify WebSockets are enabled for the Cloudflare zone.

Adding Service Auth to a whole-site Access application can give the device
access to that application. A dedicated device Access application/endpoint is
recommended for least privilege. The current `/ws` backend accepts writes;
this client only requests frames, but that is **not server-enforced read-only
authorization**. Infrastructure/backend authorization changes are separate work.

## Tests (no board credentials required)

```sh
python3 -m unittest discover -s interstate/tests -v
```

Uses Python's standard library. TLS integration tests additionally require
OpenSSL and create disposable test certificates under `/tmp/opencode` when
available, or the platform's temporary directory otherwise.

For import/validation smoke testing on the board without installing files:

```sh
python3 -m mpremote connect /dev/ttyACM1 mount interstate exec 'import transport, protocol; print("Imports OK")'
```

For the more complete credential-free, offscreen board smoke checks:

```sh
python3 -m mpremote connect /dev/ttyACM1 mount interstate run interstate/tests/board_smoke.py
```

Finite live connection test (requires staged credentials and runtime files):

```sh
python3 -m mpremote connect /dev/ttyACM1 run interstate/tests/board_connection.py
```

Direct dim RGB bars, default renderer then explicit RGB888, 25 seconds each:

```sh
python3 -m mpremote connect /dev/ttyACM1 run interstate/tests/board_panel.py
```

`mpremote` operations interrupt any currently running program. Confirm serial
permissions first; prefer the verified `/dev/serial/by-id/...` path if ACM port
numbers change. Close other serial terminals while using `mpremote`.

## Stage on the board (only after configuration)

First preserve the CURRENT board filesystem in a new, ignored backup; never
overwrite `board-backup-original/`. A timestamped directory can be used:

```sh
python3 -m mpremote connect /dev/ttyACM1 fs cp -r :/ interstate/board-backup-before-deploy
chmod -R go-rwx interstate/board-backup-before-deploy
```

Use a new backup name for each subsequent deployment. Inspect existing paths
for conflicts before uploading. These new root-level modules intentionally do
not overwrite the original empty `lib/client.py` or `lib/uwebsockets/`.

Upload the explicit runtime modules, credentials, and certificate, but not
`main.py` yet. `fs mkdir :certs` is only needed if the directory does not exist:

```sh
python3 -m mpremote connect /dev/ttyACM1 fs cp interstate/config.py interstate/protocol.py interstate/transport.py interstate/client.py interstate/wifi.py interstate/display.py interstate/secrets.py :/
python3 -m mpremote connect /dev/ttyACM1 fs mkdir :certs
python3 -m mpremote connect /dev/ttyACM1 fs cp interstate/certs/root.der :certs/root.der
```

Run manually first, with visible logs (Ctrl+C to stop):

```sh
python3 -m mpremote connect /dev/ttyACM1 exec 'import client; client.run()'
```

Verify real board certificate/hostname rejection, token rejection, initial grid,
RGB corner markers/orientation, safe brightness, idle heartbeat, Wi-Fi/server
loss recovery, and sustained full-frame updates/free heap before enabling boot.
Host TLS tests alone do not prove the board's TLS implementation is correct.

Once those checks pass, install the boot entry point LAST:

```sh
python3 -m mpremote connect /dev/ttyACM1 fs cp interstate/main.py :main.py
python3 -m mpremote connect /dev/ttyACM1 reset
```

Finally test a real power cycle with no serial session/computer attached. Keep
all edits local under `interstate/` and transfer those same files; do not make
unrecorded REPL edits to the board's source files.

## Runtime and limitations

- Deploy the updated server first, then copy `client.py`, `display.py`, and
  `transport.py` to the device and restart. Keep the existing URL and credentials.
- The device adds `?format=rgb888-delta` and sends `next` on connect and after
  each completed render. The first reply is always a full snapshot (byte 0,
  then 6,144 bytes of row-major RGB). Later replies can instead carry byte 1
  and a sequence of 5-byte records: big-endian pixel index (`y*64+x`), R, G, B.
  The server compares the latest board against that connection's last render,
  sends whichever encoding is smaller, and waits if the pixels are identical.
- For hardware measurements, play a looping GIF during the 65-second
  `tests/board_connection.py` run. Compare the reported fps and mean render ms
  for sparse and full-color GIFs; also try Stop during sustained playback.
- The last valid frame stays visible during reconnects. The onboard LED is
  amber while connecting, green online, and red after a connection failure.
- Sends masked WebSocket ping/pong frames, checks matching heartbeat replies,
  bounds headers/frame sizes, handles fragmented messages, and retries with jitter.
- No compression, OAuth refresh, OTA updates, or captive portal.
- Logs omit exception details, URLs, payloads and credentials. Use targeted,
  redacted diagnostics when debugging, not blanket printing of request headers.
- DNS and NTP resolution inherit the firmware resolver's own timeout behavior.

## Recovery and migration

Connect using `mpremote repl`; Ctrl+C interrupts the client, Ctrl+] exits.
`mpremote` raw mode can interrupt/reset the program to manage files. If needed,
disable only the newly installed startup file:

```sh
python3 -m mpremote connect /dev/ttyACM1 fs rm :main.py
```

The original board had no `main.py`; removing this new entry point restores
that startup state. Restore only specifically backed-up files if other paths
were replaced. Do not flash a filesystem firmware image to recover ordinary
Python errors: it may erase the board's files.

To move to Traefik, keep the protocol and change `WS_URL`, `AUTH_HEADERS`, and
the root CA as necessary. A public CA certificate renewed under the same root
normally needs no board update. A browser-only Authentik redirect will not work:
provide a machine-authenticated endpoint, e.g. a backend-validated device token.
If using short-lived OAuth tokens, add an explicit token-refresh provider later.

Rotate expired/leaked device tokens through local `secrets.py` provisioning.
Keep token expiration reminders and document any root CA replacement.
