import json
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

        return clock, WS(), SimpleNamespace(render=frames.append), frames

    def test_initial_request_valid_grid_and_unknown_messages(self):
        grid = [[[255, 0, 0]]]
        payloads = [b"{", b'{"type":"greeting"}',
                    json.dumps({"type": "color", "grid": grid}).encode(), None]
        clock, ws, display, frames = self.setup_session(payloads)
        with patch.object(client, "time", clock), patch("builtins.print"), self.assertRaises(KeyboardInterrupt):
            client.session(ws, display, self.settings())
        self.assertEqual(ws.sent, ['{"type":"get_grid"}'])
        self.assertEqual(frames, [grid])
        self.assertGreaterEqual(len(ws.pings), 2)

    def test_heartbeat_timeout_even_with_greetings(self):
        clock, ws, display, _ = self.setup_session([b'{"type":"greeting"}'] * 5, reply=False)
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
        display.status("online")
        self.assertEqual(display.board.led, (0, 8, 0))


if __name__ == "__main__":
    unittest.main()
