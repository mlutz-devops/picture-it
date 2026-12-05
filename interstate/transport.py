"""Bounded RFC 6455 client over verified TLS, for MicroPython and host tests.

No redirects, compression, unsolicited extensions, or server-masked frames.
Nonblocking reads preserve partial frames across finite receive windows.
"""

import binascii
import errno
import hashlib
import os
import re
import select
import socket
import ssl
import struct
import time


class ProtocolError(Exception):
    pass


class AuthenticationError(Exception):
    pass


class ConnectionClosed(OSError):
    pass


def ticks_ms():
    if hasattr(time, "ticks_ms"):
        return time.ticks_ms()
    return int(time.monotonic() * 1000)


def ticks_diff(a, b):
    if hasattr(time, "ticks_diff"):
        return time.ticks_diff(a, b)
    return a - b


def parse_url(url):
    """Return (DNS/IP hostname, port, HTTP target, Host header); WSS only."""
    if not isinstance(url, str) or not url.startswith("wss://"):
        raise ValueError("A wss:// URL is required")
    if any(ord(c) < 33 or ord(c) > 126 for c in url) or "#" in url or "\\" in url:
        raise ValueError("URL must be ASCII without whitespace or fragments")
    rest = url[6:]
    end = len(rest)
    for char in ("/", "?"):
        pos = rest.find(char)
        if pos >= 0:
            end = min(end, pos)
    authority = rest[:end]
    target = rest[end:] or "/"
    if target.startswith("?"):
        target = "/" + target
    if "@" in authority:
        raise ValueError("URL credentials are not supported")
    host = authority
    port = 443
    if authority.startswith("["):
        closing = authority.find("]")
        if closing < 0:
            raise ValueError("Invalid IPv6 URL")
        host = authority[1:closing]
        suffix = authority[closing + 1:]
        if not host or not re.match("^[0-9A-Fa-f:]+$", host):
            raise ValueError("Invalid IPv6 hostname")
        if suffix:
            if not suffix.startswith(":"):
                raise ValueError("Invalid port")
            port = int(suffix[1:])
    else:
        if ":" in authority:
            host, port_text = authority.split(":", 1)
            port = int(port_text)
        if not host or not re.match("^[A-Za-z0-9.-]+$", host):
            raise ValueError("Invalid hostname")
    if not 1 <= port <= 65535:
        raise ValueError("Invalid port")
    return host, port, target, authority


def validate_headers(headers):
    if not isinstance(headers, dict):
        raise ValueError("AUTH_HEADERS must be a dictionary")
    forbidden = (
        "host", "connection", "upgrade", "content-length", "transfer-encoding",
        "origin", "proxy-authorization",
    )
    size = 0
    for name, value in headers.items():
        if not isinstance(name, str) or not isinstance(value, str):
            raise ValueError("Headers must be strings")
        if (any(ord(c) < 33 or ord(c) > 126 for c in name)
                or not re.match("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$", name)):
            raise ValueError("Invalid authentication header name")
        lower = name.lower()
        if lower in forbidden or lower.startswith("sec-websocket-"):
            raise ValueError("Cannot override reserved handshake headers")
        if any(ord(c) < 32 or ord(c) > 126 for c in value):
            raise ValueError("Invalid authentication header value")
        size += len(name) + len(value) + 4
    if size > 4096:
        raise ValueError("Authentication headers exceed size limit")


def tls_context(ca_file):
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
    context.verify_mode = ssl.CERT_REQUIRED
    # CPython exposes this flag; MicroPython/mbedTLS uses server_hostname below.
    if hasattr(context, "check_hostname"):
        context.check_hostname = True
    with open(ca_file, "rb") as certificate:
        ca = certificate.read()
    if not ca or len(ca) > 16384:
        raise ValueError("Invalid CA certificate size")
    context.load_verify_locations(cadata=ca)
    return context


def _would_wait(error):
    for name in ("SSLWantReadError", "SSLWantWriteError"):
        kind = getattr(ssl, name, None)
        if kind is not None and isinstance(error, kind):
            return True
    return bool(error.args) and error.args[0] in (
        errno.EAGAIN, getattr(errno, "EWOULDBLOCK", errno.EAGAIN),
    )


class Stream:
    def __init__(self, sock, write_timeout_ms):
        self.sock = sock
        self.write_timeout_ms = write_timeout_ms

    def wait(self, event, timeout_ms):
        if timeout_ms <= 0:
            return False
        poll = select.poll()
        poll.register(self.sock, event)
        return bool(poll.poll(timeout_ms))

    def read(self, timeout_ms):
        started = ticks_ms()
        while True:
            event = select.POLLIN
            try:
                data = self.sock.read(4096)
            except OSError as error:
                if not _would_wait(error):
                    raise
                if type(error).__name__ == "SSLWantWriteError":
                    event = select.POLLOUT
                data = None
            if data is not None:
                if not data:
                    raise ConnectionClosed("Peer disconnected")
                return data
            remaining = timeout_ms - ticks_diff(ticks_ms(), started)
            if not self.wait(event, remaining):
                return None

    def write(self, data):
        view = memoryview(data)
        position = 0
        started = ticks_ms()
        while position < len(view):
            event = select.POLLOUT
            try:
                count = self.sock.write(view[position:])
            except OSError as error:
                if not _would_wait(error):
                    raise
                if type(error).__name__ == "SSLWantReadError":
                    event = select.POLLIN
                count = None
            if count is not None:
                if count == 0:
                    raise ConnectionClosed("Write failed")
                position += count
            else:
                remaining = self.write_timeout_ms - ticks_diff(ticks_ms(), started)
                if not self.wait(event, remaining):
                    raise OSError("Write timed out")
            if ticks_diff(ticks_ms(), started) > self.write_timeout_ms:
                raise OSError("Write timed out")

    def close(self):
        self.sock.close()


def handshake(stream, host_header, target, headers, max_header_bytes, timeout_ms):
    validate_headers(headers)
    key = binascii.b2a_base64(os.urandom(16)).strip()
    request = [
        "GET %s HTTP/1.1" % target,
        "Host: %s" % host_header,
        "Upgrade: websocket", "Connection: Upgrade",
        "Sec-WebSocket-Key: %s" % key.decode(),
        "Sec-WebSocket-Version: 13",
    ]
    request.extend("%s: %s" % item for item in headers.items())
    stream.write(("\r\n".join(request) + "\r\n\r\n").encode())
    response = bytearray()
    started = ticks_ms()
    while True:
        end = response.find(b"\r\n\r\n")
        if end >= 0:
            if end + 4 > max_header_bytes:
                raise ProtocolError("HTTP headers too large")
            break
        if len(response) > max_header_bytes:
            raise ProtocolError("HTTP headers too large")
        remaining = timeout_ms - ticks_diff(ticks_ms(), started)
        if remaining <= 0:
            raise OSError("Handshake timed out")
        chunk = stream.read(remaining)
        if chunk is None:
            raise OSError("Handshake timed out")
        response.extend(chunk)
    lines = bytes(response[:end]).split(b"\r\n")
    status = lines[0].split(b" ")
    if len(status) < 2:
        raise ProtocolError("Invalid HTTP response")
    if status[1] in (b"301", b"302", b"303", b"307", b"308", b"401", b"403"):
        raise AuthenticationError("Access denied or redirect")
    if status[0] != b"HTTP/1.1" or status[1] != b"101":
        raise ProtocolError("WebSocket upgrade rejected")
    received = {}
    for line in lines[1:]:
        if b":" not in line:
            raise ProtocolError("Invalid HTTP header")
        name, value = line.split(b":", 1)
        name = name.strip().lower()
        # Repeated Set-Cookie and other unrelated response headers are legal.
        # Retain only handshake fields; never store Access session cookies.
        if name not in (b"upgrade", b"connection", b"sec-websocket-accept",
                        b"sec-websocket-extensions", b"sec-websocket-protocol"):
            continue
        if name in received:
            raise ProtocolError("Duplicate HTTP header")
        received[name] = value.strip()
    accept = binascii.b2a_base64(hashlib.sha1(
        key + b"258EAFA5-E914-47DA-95CA-C5AB0DC85B11",
    ).digest()).strip()
    if received.get(b"sec-websocket-accept") != accept:
        raise ProtocolError("Invalid WebSocket accept key")
    if received.get(b"upgrade", b"").lower() != b"websocket":
        raise ProtocolError("Missing WebSocket upgrade")
    tokens = [v.strip().lower() for v in received.get(b"connection", b"").split(b",")]
    if b"upgrade" not in tokens:
        raise ProtocolError("Missing Connection upgrade")
    if b"sec-websocket-extensions" in received or b"sec-websocket-protocol" in received:
        raise ProtocolError("Unrequested WebSocket extension or subprotocol")
    return response[end + 4:]


class WebSocket:
    def __init__(self, stream, max_message_bytes, initial=b"", binary=False):
        self.data_opcode = 2 if binary else 1
        self.stream = stream
        self.limit = max_message_bytes
        self.buffer = bytearray(initial)
        self.fragments = None
        self.open = True
        self.last_pong = None

    def send_frame(self, opcode, data=b""):
        if not self.open:
            raise ConnectionClosed("Connection closed")
        if opcode >= 8 and len(data) > 125:
            raise ProtocolError("Control frame too large")
        length = len(data)
        if length > self.limit:
            raise ProtocolError("Outgoing message too large")
        if length < 126:
            header = bytes((0x80 | opcode, 0x80 | length))
        elif length < 65536:
            header = struct.pack("!BBH", 0x80 | opcode, 0xFE, length)
        else:
            header = struct.pack("!BBQ", 0x80 | opcode, 0xFF, length)
        mask = os.urandom(4)
        payload = bytearray(length)
        for i in range(length):
            payload[i] = data[i] ^ mask[i % 4]
        self.stream.write(header + mask)
        self.stream.write(payload)

    def send_text(self, message):
        self.send_frame(1, message.encode("utf-8"))

    def ping(self, payload):
        self.send_frame(9, payload)

    def _frame(self):
        buf = self.buffer
        if len(buf) < 2:
            return None
        first, second = buf[0], buf[1]
        opcode = first & 15
        final = bool(first & 128)
        if first & 112 or second & 128 or opcode not in (0, self.data_opcode, 8, 9, 10):
            raise ProtocolError("Unsupported or malformed WebSocket frame")
        length = second & 127
        position = 2
        if length == 126:
            if len(buf) < 4:
                return None
            length = struct.unpack("!H", buf[2:4])[0]
            position = 4
            if length < 126:
                raise ProtocolError("Nonminimal frame length")
        elif length == 127:
            if len(buf) < 10:
                return None
            length = struct.unpack("!Q", buf[2:10])[0]
            position = 10
            if length < 65536 or length >= (1 << 63):
                raise ProtocolError("Invalid frame length")
        if opcode >= 8:
            if not final or length > 125:
                raise ProtocolError("Invalid control frame")
        else:
            if (opcode == 0) != (self.fragments is not None):
                raise ProtocolError("Invalid continuation sequence")
            accumulated = len(self.fragments) if self.fragments is not None else 0
            if length + accumulated > self.limit:
                raise ProtocolError("Incoming message too large")
        if len(buf) < position + length:
            return None
        payload = buf[position:position + length]
        # MicroPython bytearray does not support slice deletion.
        self.buffer = buf[position + length:]
        return final, opcode, payload

    def recv(self, timeout_ms):
        """Return one complete data message, or None on a receive deadline."""
        started = ticks_ms()
        while self.open:
            frame = self._frame()
            if frame is not None:
                final, opcode, payload = frame
                if opcode == 8:
                    if len(payload) == 1:
                        raise ProtocolError("Invalid close payload")
                    if len(payload) >= 2:
                        code = struct.unpack("!H", payload[:2])[0]
                        if code < 1000 or code >= 5000 or code in (1004, 1005, 1006, 1015):
                            raise ProtocolError("Invalid close code")
                        payload[2:].decode("utf-8")
                    self.send_frame(8, payload)
                    raise ConnectionClosed("Server closed WebSocket")
                if opcode == 9:
                    self.send_frame(10, payload)
                elif opcode == 10:
                    self.last_pong = bytes(payload)
                elif opcode == self.data_opcode and final:
                    if opcode == 1:
                        payload.decode("utf-8")
                    return payload
                elif opcode == self.data_opcode:
                    self.fragments = payload
                elif opcode == 0:
                    self.fragments.extend(payload)
                    if final:
                        payload = self.fragments
                        self.fragments = None
                        if self.data_opcode == 1:
                            payload.decode("utf-8")
                        return payload
            remaining = timeout_ms - ticks_diff(ticks_ms(), started)
            if remaining <= 0:
                return None
            if frame is not None:
                continue
            chunk = self.stream.read(remaining)
            if chunk is None:
                return None
            self.buffer.extend(chunk)
            # One partial message plus at most one read chunk is retained.
            if len(self.buffer) > self.limit + 4096 + 10:
                raise ProtocolError("Receive buffer limit exceeded")
        raise ConnectionClosed("Connection closed")

    def close(self):
        # Cleanup must not mask a Ctrl+C or block on an unreachable peer.
        self.open = False
        try:
            self.stream.close()
        except OSError:
            pass


def connect(config, headers, panel=False):
    host, port, target, host_header = parse_url(config.WS_URL)
    if panel:
        target += ("&" if "?" in target else "?") + "format=rgb888-delta"
    validate_headers(headers)
    context = tls_context(config.TLS_CA_FILE)
    # DNS resolution itself is subject to the platform resolver's timeout.
    addresses = socket.getaddrinfo(host, port, 0, socket.SOCK_STREAM)
    last_error = None
    for family, kind, protocol, _, address in addresses:
        raw = socket.socket(family, kind, protocol)
        secure = None
        try:
            raw.settimeout(config.CONNECT_TIMEOUT_SECONDS)
            raw.connect(address)
            secure = context.wrap_socket(raw, server_hostname=host)
            if hasattr(secure, "setblocking"):
                secure.setblocking(False)
            else:
                raw.setblocking(False)
            stream = Stream(secure, config.CONNECT_TIMEOUT_SECONDS * 1000)
            initial = handshake(
                stream, host_header, target, headers,
                config.MAX_HTTP_HEADER_BYTES, config.CONNECT_TIMEOUT_SECONDS * 1000,
            )
            limit = 1 + config.DISPLAY_WIDTH * config.DISPLAY_HEIGHT * 3 if panel else config.MAX_MESSAGE_BYTES
            return WebSocket(stream, limit, initial, binary=panel)
        except BaseException as error:
            if secure is not None:
                secure.close()
            else:
                raw.close()
            if not isinstance(error, OSError):
                raise
            last_error = error
    if last_error is not None:
        raise last_error
    raise OSError("No server addresses resolved")
