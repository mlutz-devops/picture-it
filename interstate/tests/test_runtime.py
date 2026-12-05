from pathlib import Path
import sys
from types import SimpleNamespace
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import client
from display import Display


class SessionTests(unittest.TestCase):
    def settings(self):
        return SimpleNamespace(
            DISPLAY_WIDTH=1, DISPLAY_HEIGHT=1, READ_TIMEOUT_MS=1000,
            HEARTBEAT_INTERVAL_MS=1000, HEARTBEAT_TIMEOUT_MS=1000,
        )

    def setup_session(self, payloads, reply=True):
        clock = SimpleNamespace(now=0)
        clock.ticks_ms = lambda: clock.now
        clock.ticks_diff = lambda a, b: a - b
        frames = []

        class WS:
            last_pong = None
            sent = []
            pings = []

            def send_text(self, text):
                self.sent.append(text)

            def ping(self, payload):
                self.pings.append(payload)
                if reply:
                    self.last_pong = payload

            def recv(self, timeout):
                clock.now += timeout
                if not payloads:
                    raise KeyboardInterrupt
                return payloads.pop(0)

        return clock, WS(), SimpleNamespace(render_packet=lambda data, initial: frames.append((data, initial))), frames

    def test_request_after_render_but_not_receive_timeout(self):
        grid = b'\xff\x00\x00'
        payloads = [None, grid, None]
        clock, ws, display, frames = self.setup_session(payloads)
        with patch.object(client, "time", clock), patch("builtins.print"), self.assertRaises(KeyboardInterrupt):
            client.session(ws, display, self.settings())
        self.assertEqual(ws.sent, ["next", "next"])
        self.assertEqual(frames, [(grid, True)])
        self.assertGreaterEqual(len(ws.pings), 2)

    def test_heartbeat_timeout_even_with_frames(self):
        clock, ws, display, _ = self.setup_session([b'abc'] * 5, reply=False)
        with patch.object(client, "time", clock), self.assertRaisesRegex(OSError, "heartbeat"):
            client.session(ws, display, self.settings())


class DisplayTests(unittest.TestCase):
    def test_brightness_and_rotation(self):
        class Graphics:
            def __init__(self, **kwargs):
                self.pixels = []

            def create_pen(self, r, g, b):
                return r, g, b

            def set_pen(self, pen):
                self.pen = pen

            def clear(self):
                pass

            def pixel(self, x, y):
                self.pixels.append((x, y, self.pen))

        class Board:
            PANEL_GENERIC = 0
            COLOR_ORDER_RGB = 0

            def __init__(self, **kwargs):
                self.updates = 0

            def update(self):
                self.updates += 1

            def set_led(self, *values):
                self.led = values

        modules = {
            "interstate75": SimpleNamespace(Interstate75=Board, DISPLAY_INTERSTATE75_2X1=1),
            "picographics": SimpleNamespace(PicoGraphics=Graphics, PEN_RGB888=7),
        }
        settings = SimpleNamespace(
            DISPLAY_WIDTH=2, DISPLAY_HEIGHT=1, DISPLAY_BRIGHTNESS=0.2,
            DISPLAY_ROTATION=180, PANEL_TYPE="PANEL_GENERIC", COLOR_ORDER="COLOR_ORDER_RGB",
            STB_INVERT=False,
        )
        with patch.dict(sys.modules, modules):
            display = Display(settings)
        display.render([[[255, 0, 0], [0, 255, 0]]])
        self.assertEqual(display.graphics.pixels, [(1, 0, (51, 0, 0)), (0, 0, (0, 51, 0))])
        self.assertEqual(display.board.updates, 2)
        display.graphics.pixels.clear()
        full = b'\x00\xff\x00\x00\x00\xff\x00'
        delta = b'\x01\x00\x01\x00\x00\xff'
        with self.assertRaises(ValueError):
            display.render_packet(delta, True)
        display.render_packet(full, True)
        for bad in (b'', delta[:-1], b'\x01\xff\xff\x00\x00\x00', full[:-1]):
            with self.assertRaises(ValueError):
                display.render_packet(bad, False)
        display.render_packet(delta, False)
        self.assertEqual(display.graphics.pixels, [(1, 0, (51, 0, 0)), (0, 0, (0, 51, 0)), (0, 0, (0, 0, 51))])
        display.status("online")
        self.assertEqual(display.board.led, (0, 8, 0))


if __name__ == "__main__":
    unittest.main()
