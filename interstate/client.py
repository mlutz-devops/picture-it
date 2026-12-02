"""Power-on lifecycle. Cloudflare-specific details exist only in configuration."""

import gc
import os
import time

from protocol import decode_grid, validate_config
from transport import AuthenticationError, connect


def retry_delay(base, maximum, random_byte):
    """Bounded 75..100% jitter, including when the backoff reaches its cap."""
    return min(base, maximum) * (0.75 + random_byte / 1020)


def session(ws, display, config):
    ws.send_text('{"type":"get_grid"}')
    last_ping = time.ticks_ms()
    pending_ping = None
    ping_sent = last_ping
    while True:
        # A finite receive window preserves heartbeat deadlines under idle traffic,
        # continuous greetings, and fragmented or slowly delivered data alike.
        payload = ws.recv(config.READ_TIMEOUT_MS)
        now = time.ticks_ms()
        if pending_ping is not None and ws.last_pong == pending_ping:
            pending_ping = None
        if pending_ping is not None:
            if time.ticks_diff(now, ping_sent) >= config.HEARTBEAT_TIMEOUT_MS:
                raise OSError("WebSocket heartbeat timed out")
        elif time.ticks_diff(now, last_ping) >= config.HEARTBEAT_INTERVAL_MS:
            pending_ping = os.urandom(4)
            ws.ping(pending_ping)
            ping_sent = last_ping = now
        if payload is not None:
            try:
                grid = decode_grid(payload, config.DISPLAY_WIDTH, config.DISPLAY_HEIGHT)
            except (ValueError, UnicodeError, TypeError):
                print("Ignoring invalid display message")
            else:
                if grid is not None:
                    display.render(grid)
            # Do not retain decoded nested JSON between frames.
            payload = None
            grid = None
            gc.collect()


def run():
    import config
    import secrets
    from display import Display
    import wifi

    try:
        validate_config(config, secrets)
    except (ValueError, AttributeError):
        print("Invalid configuration; check config.py and secrets.py (values redacted)")
        return
    display = Display(config)
    backoff = config.RETRY_MIN_SECONDS
    while True:
        ws = None
        connected_at = None
        auth_failed = False
        try:
            display.status("connecting")
            print("Connecting Wi-Fi")
            wifi.connect(config, secrets)
            wifi.sync_clock(config)
            print("Connecting verified WebSocket")
            ws = connect(config, secrets.AUTH_HEADERS)
            connected_at = time.ticks_ms()
            display.status("online")
            print("WebSocket connected")
            session(ws, display, config)
        except KeyboardInterrupt:
            print("Client stopped; Ctrl+D restarts main.py")
            return
        except AuthenticationError:
            auth_failed = True
            print("Access denied or login redirect; check device token and Service Auth policy")
        except Exception as error:
            # Network/TLS exceptions can contain URLs or server-controlled text.
            print("Connection failed (%s); details redacted" % type(error).__name__)
        finally:
            if ws is not None:
                ws.close()
        display.status("error")
        if connected_at is not None:
            if time.ticks_diff(time.ticks_ms(), connected_at) >= config.STABLE_CONNECTION_MS:
                backoff = config.RETRY_MIN_SECONDS
        delay = retry_delay(backoff, config.RETRY_MAX_SECONDS, os.urandom(1)[0])
        if auth_failed:
            delay = max(delay, config.AUTH_RETRY_SECONDS)
        print("Retrying in %d seconds" % delay)
        time.sleep(delay)
        backoff = min(backoff * 2, config.RETRY_MAX_SECONDS)
        gc.collect()
