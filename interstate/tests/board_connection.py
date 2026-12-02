"""Finite hardware test using locally provisioned credentials (never printed).

After staging runtime files, from the project root:
python3 -m mpremote connect /dev/ttyACM1 run interstate/tests/board_connection.py

Updates the panel and holds a verified, authenticated connection for 65 seconds.
Does not install main.py or write board files.
"""

import gc
import os
import time

import config
import secrets
from display import Display
from protocol import decode_grid, validate_config
from transport import connect
import wifi


def run():
    phase = "configuration"
    ws = None
    try:
        validate_config(config, secrets)
        phase = "display initialization"
        display = Display(config)
        display.status("connecting")
        phase = "Wi-Fi"
        wifi.connect(config, secrets)
        print("Board Wi-Fi connected; credentials not displayed")
        phase = "clock"
        wifi.sync_clock(config)
        print("Board UTC clock year:", time.gmtime()[0])
        phase = "verified authenticated WebSocket"
        ws = connect(config, secrets.AUTH_HEADERS)
        display.status("online")
        print("Board verified TLS and authenticated WebSocket connected")
        ws.send_text('{"type":"get_grid"}')
        phase = "RGB grid and sustained heartbeat"
        started = time.ticks_ms()
        last_ping = started
        sent_at = started
        pending = None
        rendered = 0
        pongs = 0
        minimum_heap = gc.mem_free()
        while time.ticks_diff(time.ticks_ms(), started) < 65000:
            payload = ws.recv(1000)
            now = time.ticks_ms()
            if payload is not None:
                grid = decode_grid(payload, config.DISPLAY_WIDTH, config.DISPLAY_HEIGHT)
                if grid is not None:
                    display.render(grid)
                    rendered += 1
                    if rendered == 1:
                        print("Board rendered valid 64x32 initial grid at configured brightness")
                grid = payload = None
                gc.collect()
            if pending is not None and ws.last_pong == pending:
                pending = None
                pongs += 1
            if pending is not None:
                if time.ticks_diff(now, sent_at) > config.HEARTBEAT_TIMEOUT_MS:
                    raise OSError("Heartbeat timed out")
            elif time.ticks_diff(now, last_ping) >= config.HEARTBEAT_INTERVAL_MS:
                pending = os.urandom(4)
                ws.ping(pending)
                sent_at = last_ping = now
            minimum_heap = min(minimum_heap, gc.mem_free())
            if not rendered and time.ticks_diff(now, started) > 15000:
                raise ValueError("No valid initial grid")
        if not rendered or pongs < 2:
            raise ValueError("Incomplete grid/heartbeat test")
        print("PASS: sustained connection; frames:", rendered, "matching pongs:", pongs,
              "minimum observed free heap:", minimum_heap)
    except Exception as error:
        code = error.args[0] if error.args and type(error.args[0]) is int else "redacted"
        print("FAIL at", phase, "type:", type(error).__name__, "code:", code)
        # Avoid printing server responses or credential-bearing exception text.
    finally:
        if ws is not None:
            ws.close()


run()
