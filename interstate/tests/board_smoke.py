"""Run through mpremote mount; no credentials, network, or panel output needed.

From project root:
python3 -m mpremote connect /dev/ttyACM1 mount interstate run interstate/tests/board_smoke.py
"""

import binascii
import gc
import hashlib

import protocol
import transport


def run():
    for name in ("main.py", "config.py", "client.py", "wifi.py", "display.py",
                 "protocol.py", "transport.py"):
        with open("/remote/" + name) as source:
            compile(source.read(), name, "exec")
    print("All runtime modules compile on MicroPython")

    class Fake:
        def __init__(self, chunks):
            self.chunks = chunks
            self.written = bytearray()

        def read(self, timeout):
            return self.chunks.pop(0) if self.chunks else None

        def write(self, data):
            self.written.extend(data)

        def close(self):
            pass

    stream = Fake([b"\x01\x02he", b"\x89\x01p", b"\x80\x03llo"])
    ws = transport.WebSocket(stream, 32768)
    assert ws.recv(1000) == b"hello"
    assert stream.written[0] == 0x8A and stream.written[1] & 0x80
    print("Board fragmentation and masked pong smoke test passed")

    class Upgrade(Fake):
        def read(self, timeout):
            key = [line.split(b":", 1)[1].strip() for line in self.written.split(b"\r\n")
                   if line.startswith(b"Sec-WebSocket-Key:")][0]
            accept = binascii.b2a_base64(hashlib.sha1(
                key + b"258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest()).strip()
            return (b"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\n"
                    b"Connection: Upgrade\r\nSec-WebSocket-Accept: " + accept + b"\r\n\r\n")

    assert transport.handshake(Upgrade([]), "example.org", "/ws", {}, 8192, 1000) == b""
    print("Board WebSocket handshake validation smoke test passed")
    gc.collect()
    row = b"[" + b",".join([b"[255,255,255]"] * 64) + b"]"
    payload = b'{"type":"color","grid":[' + b",".join([row] * 32) + b"]}"
    grid = protocol.decode_grid(payload, 64, 32)
    assert len(grid) == 32 and len(grid[0]) == 64
    print("Board decoded full RGB grid; payload bytes:", len(payload), "free heap:", gc.mem_free())
    del payload, grid, row
    gc.collect()
    from picographics import PicoGraphics, PEN_RGB888, DISPLAY_INTERSTATE75_64X32

    graphics = PicoGraphics(display=DISPLAY_INTERSTATE75_64X32, pen_type=PEN_RGB888)
    assert isinstance(graphics.create_pen(255, 0, 0), int)
    print("Offscreen RGB888 graphics supported; no panel output started")


run()
