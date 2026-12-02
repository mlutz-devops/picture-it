"""Real local TLS/WebSocket checks; no production credentials or network needed."""

import base64
from datetime import datetime, timedelta, timezone
import hashlib
from pathlib import Path
import shutil
import socket
import ssl
import subprocess
import sys
import tempfile
import threading
from types import SimpleNamespace
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from transport import connect


@unittest.skipUnless(shutil.which("openssl"), "OpenSSL executable required")
class TLSIntegrationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        directory = "/tmp/opencode" if Path("/tmp/opencode").is_dir() else None
        cls.temp = tempfile.TemporaryDirectory(prefix="interstate-tls-", dir=directory)
        cls.addClassCleanup(cls.temp.cleanup)
        cls.path = Path(cls.temp.name)

        def openssl(*args):
            subprocess.run(["openssl", *args], cwd=cls.path, check=True,
                           stdout=subprocess.PIPE, stderr=subprocess.PIPE)

        cls.openssl = staticmethod(openssl)
        openssl("req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", "ca.key",
                "-out", "ca.pem", "-days", "2", "-subj", "/CN=Interstate Test CA",
                "-addext", "basicConstraints=critical,CA:TRUE")
        openssl("x509", "-in", "ca.pem", "-outform", "DER", "-out", "ca.der")
        openssl("req", "-new", "-newkey", "rsa:2048", "-nodes", "-keyout", "server.key",
                "-out", "server.csr", "-subj", "/CN=localhost")
        (cls.path / "extensions.cnf").write_text(
            "subjectAltName=DNS:localhost\nbasicConstraints=CA:FALSE\n"
            "keyUsage=digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\n"
        )
        openssl("x509", "-req", "-in", "server.csr", "-CA", "ca.pem",
                "-CAkey", "ca.key", "-CAcreateserial", "-out", "server.pem",
                "-days", "1", "-extfile", "extensions.cnf")
        (cls.path / "index").touch()
        (cls.path / "serial").write_text("1000\n")
        (cls.path / "newcerts").mkdir()
        (cls.path / "ca.cnf").write_text(
            "[ca]\ndefault_ca=test\n[test]\ndatabase=index\nserial=serial\n"
            "new_certs_dir=newcerts\ncertificate=ca.pem\nprivate_key=ca.key\n"
            "default_md=sha256\npolicy=policy\nx509_extensions=server\nunique_subject=no\n"
            "[policy]\ncommonName=supplied\n[server]\nsubjectAltName=DNS:localhost\n"
            "basicConstraints=CA:FALSE\nextendedKeyUsage=serverAuth\n"
        )
        now = datetime.now(timezone.utc)
        for name, start, end in (("expired.pem", -2, -1), ("future.pem", 1, 2)):
            openssl("ca", "-batch", "-notext", "-config", "ca.cnf", "-in", "server.csr",
                    "-out", name, "-startdate", (now + timedelta(days=start)).strftime("%Y%m%d%H%M%SZ"),
                    "-enddate", (now + timedelta(days=end)).strftime("%Y%m%d%H%M%SZ"))
        openssl("req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", "other.key",
                "-out", "other.pem", "-days", "2", "-subj", "/CN=Unrelated CA",
                "-addext", "basicConstraints=critical,CA:TRUE")
        openssl("x509", "-in", "other.pem", "-outform", "DER", "-out", "other.der")

    @classmethod
    def tearDownClass(cls):
        cls.temp.cleanup()

    def start_server(self, certificate="server.pem"):
        context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        context.load_cert_chain(str(self.path / certificate), str(self.path / "server.key"))
        listener = socket.socket()
        listener.bind(("127.0.0.1", 0))
        listener.listen()
        listener.settimeout(5)
        port = listener.getsockname()[1]
        requests = []
        failures = []

        def serve():
            try:
                raw, _ = listener.accept()
                raw.settimeout(5)
                with raw:
                    try:
                        with context.wrap_socket(raw, server_side=True) as stream:
                            data = bytearray()
                            while b"\r\n\r\n" not in data:
                                chunk = stream.recv(4096)
                                if not chunk:
                                    return
                                data.extend(chunk)
                            requests.append(bytes(data))
                            key = [line.split(b":", 1)[1].strip() for line in data.split(b"\r\n")
                                   if line.lower().startswith(b"sec-websocket-key:")][0]
                            accept = base64.b64encode(hashlib.sha1(
                                key + b"258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest())
                            stream.sendall(b"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\n"
                                           b"Connection: Upgrade\r\nSec-WebSocket-Accept: " + accept + b"\r\n\r\n")
                            # Fragmented message, an interleaved ping, then final text.
                            stream.sendall(b"\x01\x02he\x89\x01p\x80\x03llo")
                            stream.recv(4096)  # Client responds to the ping.
                    except ssl.SSLError:
                        pass  # Expected when the client rejects the certificate.
            except Exception as error:
                failures.append(error)
            finally:
                listener.close()

        thread = threading.Thread(target=serve, daemon=True)
        thread.start()
        return port, thread, requests, failures

    def settings(self, port, host="localhost", ca="ca.der"):
        return SimpleNamespace(
            WS_URL="wss://%s:%d/ws" % (host, port),
            TLS_CA_FILE=str(self.path / ca), CONNECT_TIMEOUT_SECONDS=2,
            MAX_HTTP_HEADER_BYTES=8192, MAX_MESSAGE_BYTES=32768,
        )

    def test_verified_wss_with_auth_and_fragmentation(self):
        port, thread, requests, failures = self.start_server()
        ws = connect(self.settings(port), {"Authorization": "Bearer TEST_ONLY"})
        try:
            self.assertEqual(ws.recv(1000), b"hello")
        finally:
            ws.close()
        thread.join(5)
        self.assertFalse(thread.is_alive())
        self.assertEqual(failures, [])
        self.assertIn(b"Authorization: Bearer TEST_ONLY\r\n", requests[0])

    def assert_tls_rejected(self, certificate="server.pem", host="localhost", ca="ca.der"):
        port, thread, requests, failures = self.start_server(certificate)
        with self.assertRaises(ssl.SSLCertVerificationError):
            connect(self.settings(port, host, ca), {"Authorization": "Bearer TEST_ONLY"})
        thread.join(5)
        self.assertFalse(thread.is_alive())
        self.assertEqual(failures, [])
        self.assertEqual(requests, [])  # Auth is never sent after a failed TLS check.

    def test_untrusted_ca(self):
        self.assert_tls_rejected(ca="other.der")

    def test_wrong_hostname(self):
        self.assert_tls_rejected(host="127.0.0.1")

    def test_expired_certificate(self):
        self.assert_tls_rejected(certificate="expired.pem")

    def test_not_yet_valid_certificate(self):
        self.assert_tls_rejected(certificate="future.pem")


if __name__ == "__main__":
    unittest.main()
