import base64
import hashlib
import json
from pathlib import Path
import struct
import sys
from types import SimpleNamespace
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import config
from client import retry_delay
from protocol import decode_grid, validate_config
from transport import (
    AuthenticationError, ConnectionClosed, ProtocolError, Stream, WebSocket,
    handshake, parse_url, validate_headers,
)


def frame(payload=b"", opcode=1, final=True):
    first = opcode | (128 if final else 0)
    if len(payload) < 126:
        return bytes((first, len(payload))) + payload
    return struct.pack("!BBH", first, 126, len(payload)) + payload


class FakeStream:
    def __init__(self, chunks=()):
        self.chunks = list(chunks)
        self.written = bytearray()
        self.closed = False

    def read(self, timeout):
        return self.chunks.pop(0) if self.chunks else None

    def write(self, data):
        self.written.extend(data)

    def close(self):
        self.closed = True


def unmask_frames(data):
    messages = []
    while data:
        opcode, length = data[0] & 15, data[1] & 127
        assert data[1] & 128
        position = 2
        if length == 126:
            length = struct.unpack("!H", data[2:4])[0]
            position = 4
        mask = data[position:position + 4]
        payload = data[position + 4:position + 4 + length]
        messages.append((opcode, bytes(b ^ mask[i % 4] for i, b in enumerate(payload))))
        data = data[position + 4 + length:]
    return messages


class ConfigTests(unittest.TestCase):
    def test_url_defaults(self):
        self.assertEqual(parse_url("wss://example.org"), (
            "example.org", 443, "/", "example.org",
        ))

    def test_url_path_port_query(self):
        self.assertEqual(parse_url("wss://example.org:8443/ws?q=1"), (
            "example.org", 8443, "/ws?q=1", "example.org:8443",
        ))
        self.assertEqual(parse_url("wss://example.org?x=1")[2], "/?x=1")
        self.assertEqual(parse_url("wss://[::1]:443/ws")[0], "::1")

    def test_bad_urls(self):
        for url in (
            "ws://example.org", "https://example.org", "wss://", "wss://x:0",
            "wss://x:65536", "wss://x:abc", "wss://a@x/ws", "wss://x/#a",
            "wss://x/\r\nX:secret", "wss://x/hello world", "wss://x/\\evil",
            "wss://YOUR_PUBLIC_HOST/ws", "wss://x\n", "wss://[::1]extra/ws",
        ):
            with self.subTest(url=url), self.assertRaises(ValueError):
                parse_url(url)

    def test_generic_headers(self):
        validate_headers({"CF-Access-Client-Id": "id", "Authorization": "Bearer token"})
        validate_headers({})

    def test_bad_headers(self):
        for headers in (
            [], {"X-Test": "a\r\nb"}, {"X Test": "x"}, {"X-Test": "x\n"},
            {"Host": "evil"}, {"Sec-WebSocket-Key": "override"},
            {"Connection": "close"}, {"Content-Length": "1"},
            {"X": 1}, {"X": "a" * 5000}, {"X-Test\n": "x"},
        ):
            with self.subTest(headers=headers), self.assertRaises(ValueError):
                validate_headers(headers)

    def test_config_and_placeholders(self):
        settings = SimpleNamespace(**{
            name: getattr(config, name) for name in dir(config) if name.isupper()
        })
        credentials = SimpleNamespace(WIFI_SSID="network", WIFI_PASSWORD="password", AUTH_HEADERS={})
        settings.WS_URL = "wss://YOUR_PUBLIC_HOST/ws"
        with self.assertRaises(ValueError):
            validate_config(settings, credentials)
        settings.WS_URL = "wss://example.org/ws"
        validate_config(settings, credentials)
        settings.HEARTBEAT_INTERVAL_MS = 0
        with self.assertRaises(ValueError):
            validate_config(settings, credentials)

    def test_backoff_is_bounded(self):
        for base in (1, 2, 60, 120):
            for random_byte in range(256):
                delay = retry_delay(base, 60, random_byte)
                self.assertLessEqual(delay, 60)
                self.assertGreaterEqual(delay, 0.75 * min(base, 60))


class GridTests(unittest.TestCase):
    def test_valid(self):
        grid = [[[255, 0, 128], [0, 1, 2]]]
        self.assertEqual(decode_grid(json.dumps({"type": "color", "grid": grid}), 2, 1), grid)

    def test_unknown_and_empty(self):
        for msg in ({"type": "greeting"}, {"type": "dw_toggle", "enabled": True},
                    {"type": "color", "grid": None}, {"type": "color"}):
            self.assertIsNone(decode_grid(json.dumps(msg), 2, 1))

    def test_invalid_grids(self):
        for grid in ([], [[]], [[[0, 0, 0]]], [[[1, 2], [1, 2, 3]]],
                     [[[256, 0, 0], [1, 2, 3]]], [[[-1, 0, 0], [1, 2, 3]]],
                     [[[True, 0, 0], [1, 2, 3]]], [[[1.2, 0, 0], [1, 2, 3]]]):
            with self.subTest(grid=grid), self.assertRaises(ValueError):
                decode_grid(json.dumps({"type": "color", "grid": grid}), 2, 1)

    def test_malformed_json(self):
        for payload in ("{", "[]", "null", "true"):
            with self.assertRaises(ValueError):
                decode_grid(payload, 2, 1)

    def test_max_grid_fits_limit(self):
        grid = [[[255, 255, 255] for _ in range(64)] for _ in range(32)]
        payload = json.dumps({"type": "color", "grid": grid}, separators=(",", ":"))
        self.assertLess(len(payload), config.MAX_MESSAGE_BYTES)
        self.assertEqual(decode_grid(payload, 64, 32), grid)


class WebSocketTests(unittest.TestCase):
    def test_partial_reads(self):
        data = frame(b'{"type":"greeting"}')
        stream = FakeStream(bytes((b,)) for b in data)
        self.assertEqual(WebSocket(stream, 100).recv(1000), b'{"type":"greeting"}')

    def test_partial_frame_across_deadline(self):
        stream = FakeStream([frame(b"hello")[:3], None])
        ws = WebSocket(stream, 100)
        self.assertIsNone(ws.recv(100))
        stream.chunks.append(b"ello")
        self.assertEqual(ws.recv(100), b"hello")

    def test_multiple_frames_one_read(self):
        ws = WebSocket(FakeStream([frame(b"one") + frame(b"two")]), 100)
        self.assertEqual(ws.recv(100), b"one")
        self.assertEqual(ws.recv(100), b"two")

    def test_fragmented_with_interleaved_control(self):
        stream = FakeStream([
            frame(b"he", final=False) + frame(b"ping", 9) + frame(b"llo", 0),
        ])
        self.assertEqual(WebSocket(stream, 100).recv(100), b"hello")
        self.assertEqual(unmask_frames(stream.written), [(10, b"ping")])

    def test_fragmented_utf8(self):
        ws = WebSocket(FakeStream([frame(b"\xc3", final=False) + frame(b"\xa9", 0)]), 100)
        self.assertEqual(ws.recv(100), "é".encode())

    def test_panel_fragmented_rgb_across_ping(self):
        stream = FakeStream([frame(b'\xff', 2, final=False) + frame(b'p', 9) + frame(b'\x00\x90', 0)])
        self.assertEqual(WebSocket(stream, 100, binary=True).recv(100), b'\xff\x00\x90')
        self.assertEqual(unmask_frames(stream.written), [(10, b'p')])

    def test_pong_recorded(self):
        ws = WebSocket(FakeStream([frame(b"abc", 10)]), 100)
        self.assertIsNone(ws.recv(100))
        self.assertEqual(ws.last_pong, b"abc")

    def test_client_masking(self):
        stream = FakeStream()
        ws = WebSocket(stream, 1000)
        ws.send_text("hello")
        ws.send_text("x" * 200)
        ws.ping(b"test")
        self.assertEqual(unmask_frames(stream.written), [(1, b"hello"), (1, b"x" * 200), (9, b"test")])

    def test_bad_frames(self):
        cases = (
            b"\xc1\x00", b"\x81\x80", frame(b"", 2), frame(b"", 0),
            frame(b"x", 9, final=False), b"\x89\x7e\x00\x7e",
            b"\x81\x7e\x00\x01", b"\x81\x7f" + struct.pack("!Q", 10),
            frame(b"x", 8), frame(b"a", final=False) + frame(b"b"),
        )
        for data in cases:
            with self.subTest(data=data), self.assertRaises(ProtocolError):
                WebSocket(FakeStream([data]), 100).recv(100)

    def test_oversize_rejected_before_body(self):
        for data in (b"\x81\x7e\x01\x00", b"\x81\x7f" + struct.pack("!Q", 100000)):
            with self.assertRaises(ProtocolError):
                WebSocket(FakeStream([data]), 100).recv(100)

    def test_fragment_sum_limit(self):
        data = frame(b"a" * 60, final=False) + frame(b"b" * 60, 0)
        with self.assertRaises(ProtocolError):
            WebSocket(FakeStream([data]), 100).recv(100)

    def test_close_reply(self):
        stream = FakeStream([frame(struct.pack("!H", 1000), 8)])
        ws = WebSocket(stream, 100)
        with self.assertRaises(ConnectionClosed):
            ws.recv(100)
        self.assertEqual(unmask_frames(stream.written), [(8, struct.pack("!H", 1000))])
        ws.close()
        self.assertTrue(stream.closed)

    def test_invalid_utf8(self):
        with self.assertRaises(UnicodeError):
            WebSocket(FakeStream([frame(b"\xff")]), 100).recv(100)

    def test_continuous_control_frames_obey_deadline(self):
        ws = WebSocket(FakeStream([frame(b"", 9) * 100]), 100)
        with patch("transport.ticks_ms", side_effect=range(1000)):
            self.assertIsNone(ws.recv(5))
        self.assertGreater(len(ws.buffer), 0)


class HandshakeTests(unittest.TestCase):
    KEY = b"0123456789abcdef"

    def response(self):
        key = base64.b64encode(self.KEY)
        accept = base64.b64encode(hashlib.sha1(key + b"258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest())
        return (b"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\n"
                b"Connection: keep-alive, Upgrade\r\nSec-WebSocket-Accept: " + accept + b"\r\n\r\n")

    def call(self, stream, limit=8192):
        with patch("transport.os.urandom", return_value=self.KEY):
            return handshake(stream, "example.org", "/ws", {"Authorization": "Bearer secret"}, limit, 100)

    def test_success_with_immediate_frame(self):
        stream = FakeStream([self.response() + frame(b"hi")])
        self.assertEqual(self.call(stream), frame(b"hi"))
        self.assertIn(b"Authorization: Bearer secret\r\n", stream.written)

    def test_short_reads(self):
        self.assertEqual(self.call(FakeStream([bytes((b,)) for b in self.response()])), b"")

    def test_bad_accept(self):
        with self.assertRaises(ProtocolError):
            self.call(FakeStream([self.response().replace(b"Sec-WebSocket-Accept:", b"Wrong:")]))

    def test_auth_and_redirects(self):
        for status in (301, 302, 303, 307, 308, 401, 403):
            stream = FakeStream([("HTTP/1.1 %d Denied\r\n\r\n" % status).encode()])
            with self.subTest(status=status), self.assertRaises(AuthenticationError) as error:
                self.call(stream)
            self.assertNotIn("secret", str(error.exception))
            self.assertEqual(stream.written.count(b"GET "), 1)

    def test_header_limit(self):
        with self.assertRaises(ProtocolError):
            self.call(FakeStream([self.response()]), limit=20)

    def test_unrequested_extensions(self):
        response = self.response().replace(b"\r\n\r\n", b"\r\nSec-WebSocket-Extensions: permessage-deflate\r\n\r\n")
        with self.assertRaises(ProtocolError):
            self.call(FakeStream([response]))

    def test_duplicate_header(self):
        response = self.response().replace(b"\r\n\r\n", b"\r\nUpgrade: websocket\r\n\r\n")
        with self.assertRaises(ProtocolError):
            self.call(FakeStream([response]))

    def test_repeated_cookies_are_allowed_and_not_used(self):
        response = self.response().replace(
            b"\r\n\r\n", b"\r\nSet-Cookie: first=one\r\nSet-Cookie: second=two\r\n\r\n",
        )
        self.assertEqual(self.call(FakeStream([response])), b"")


class StreamTests(unittest.TestCase):
    def test_partial_writes_and_would_block(self):
        class Socket:
            output = bytearray()
            first = True

            def write(self, data):
                if self.first:
                    self.first = False
                    raise BlockingIOError(11, "wait")
                self.output.extend(data[:2])
                return min(2, len(data))

        sock = Socket()
        with patch.object(Stream, "wait", return_value=True):
            Stream(sock, 100).write(b"hello")
        self.assertEqual(sock.output, b"hello")

    def test_idle_read_and_peer_close(self):
        sock = SimpleNamespace(read=lambda length: None)
        with patch.object(Stream, "wait", return_value=False):
            self.assertIsNone(Stream(sock, 100).read(10))
        sock.read = lambda length: b""
        with self.assertRaises(ConnectionClosed):
            Stream(sock, 100).read(10)


if __name__ == "__main__":
    unittest.main()
