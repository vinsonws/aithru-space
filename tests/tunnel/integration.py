"""Run the shipping binaries over real loopback UDP/TCP sockets."""
import base64
import concurrent.futures
import errno
import hashlib
import http.client
import os
from pathlib import Path
import re
import select
import signal
import socket
import subprocess
import sys
import threading
import time
from contextlib import ExitStack, contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

TMP = Path(sys.argv[1])
HOST = "127.0.0.1"
PROTOCOLS = ("quic", "tcp", "wss")
HEADER = {"X-Aithru-Tunnel-Test": "1"}


class Echo(BaseHTTPRequestHandler):
    def do_POST(self):
        data = self.rfile.read(int(self.headers["Content-Length"]))
        if self.path == "/parallel?q=1":
            self.server.parallel.wait(timeout=10)
            assert self.server.release.wait(10)
        if self.path == "/applied":
            self.server.applied += 1
            self.connection.shutdown(socket.SHUT_RDWR)
            return
        self.send_response(200)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        if self.path == "/events":
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            self.wfile.write(b"data: before\n\n")
            if self.server.release.wait(225):
                self.wfile.write(b"data: after\n\n")
            return
        if self.path != "/hold":
            self.send_error(404)
            return
        self.server.entered.set()
        if select.select([self.connection], [], [], 15)[0]:
            if not self.connection.recv(1):
                self.server.cancelled.set()

    def log_message(self, *args):
        pass


class Upstream(ThreadingHTTPServer):
    request_queue_size = 64

    def reset(self):
        self.entered = threading.Event()
        self.cancelled = threading.Event()
        self.all_entered = threading.Event()
        self.release = threading.Event()
        self.parallel = threading.Barrier(19, action=self.all_entered.set)
        self.applied = 0


def certificate(name):
    conf = TMP / f"{name}.cnf"
    conf.write_text("[req]\nprompt=no\ndistinguished_name=dn\nx509_extensions=ext\n"
                    f"[dn]\nCN={name}\n[ext]\nsubjectAltName=IP:127.0.0.1\n"
                    "basicConstraints=critical,CA:TRUE\n")
    subprocess.run(["openssl", "req", "-new", "-x509", "-newkey", "rsa:2048",
                    "-nodes", "-days", "1", "-config", str(conf),
                    "-keyout", str(TMP / f"{name}.key"), "-out", str(TMP / f"{name}.crt")],
                   check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def secret(name):
    raw = os.urandom(32)
    path = TMP / name
    path.write_bytes(base64.urlsafe_b64encode(raw).rstrip(b"="))
    path.chmod(0o600)
    return hashlib.sha256(raw).hexdigest()


@contextmanager
def process(args, label):
    log = TMP / (label + ".log")
    with log.open("wb") as output:
        proc = subprocess.Popen(args, stdout=output, stderr=subprocess.STDOUT)
        try:
            yield proc, log
        except BaseException:
            print(log.read_text(), file=sys.stderr)
            raise
        finally:
            proc.terminate()
            try:
                proc.wait(timeout=3)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
    if "DATA RACE" in log.read_text():
        raise AssertionError("Go race detector: " + log.read_text())


def until(check, timeout=15):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if check():
            return
        time.sleep(0.04)
    raise AssertionError(f"condition timed out after {timeout}s")


class Fixture:
    def __init__(self, upstream, digest):
        self.upstream = upstream
        self.digest = digest
        self.ports = {}
        # Hold all TCP reservations until the four endpoints are chosen.
        with ExitStack() as sockets:
            for p in (*PROTOCOLS, "ingress"):
                sock = sockets.enter_context(socket.socket(
                    type=socket.SOCK_DGRAM if p == "quic" else socket.SOCK_STREAM))
                sock.bind((HOST, 0))
                self.ports[p] = sock.getsockname()[1]
        self.seq = 0

    def addr(self, p):
        return f"{HOST}:{self.ports[p]}"

    def cloud(self, enabled, shared_addr=None):
        self.seq += 1
        args = [TMP / "cloud", "-cert", TMP / "server.crt", "-key", TMP / "server.key",
                "-credential-id", "demo", "-secret-sha256", self.digest, "-ingress", self.addr("ingress")]
        for p in enabled:
            args.extend(["-" + p, shared_addr or self.addr(p)])
        return process(args, f"cloud-{self.seq}")

    def gateway(self, mode, ca="server", key="valid", endpoints=None):
        self.seq += 1
        args = [TMP / "gateway", "-credential-id", "demo", "-secret-file", TMP / key,
                "-ca", TMP / f"{ca}.crt", "-transport", mode]
        if endpoints is None:
            endpoints = {p: self.addr(p) for p in PROTOCOLS}
        for p, endpoint in endpoints.items():
            args.extend(["-" + p, endpoint])
        args.append(f"echo=http://{HOST}:{self.upstream.server_port}")
        return process(args, f"gateway-{self.seq}")

    def post(self, path="/proxy/echo/post", data=b"hello", headers=None):
        conn = http.client.HTTPConnection(HOST, self.ports["ingress"], timeout=15)
        try:
            conn.request("POST", path, data, headers=HEADER | (headers or {}))
            response = conn.getresponse()
            return response.status, response.read()
        finally:
            conn.close()

    def ready(self, log, expected):
        until(lambda: f"transport={expected} session=" in log.read_text())
        assert self.post() == (200, b"hello")

    def multiplex(self):
        self.upstream.reset()
        stalled = socket.create_connection((HOST, self.ports["ingress"]), timeout=5)
        with stalled:
            stalled.sendall((f"GET /proxy/echo/hold HTTP/1.1\r\nHost: {self.addr('ingress')}\r\n"
                             "X-Aithru-Tunnel-Test: 1\r\n\r\n").encode())
            assert self.upstream.entered.wait(5)
            with concurrent.futures.ThreadPoolExecutor(max_workers=19) as pool:
                payloads = [os.urandom(16384) for _ in range(19)]
                futures = [pool.submit(self.post, "/proxy/echo/parallel?q=1", b) for b in payloads]
                assert self.upstream.all_entered.wait(10), "20 streams did not coexist"
                stalled.close()
                assert self.upstream.cancelled.wait(5), "cancel did not reach upstream"
                self.upstream.release.set()
                for f, b in zip(futures, payloads):
                    assert f.result() == (200, b)


def shared_port(ingress):
    # A free TCP port may already be in use by a UDP service.
    for _ in range(20):
        with socket.socket() as tcp, socket.socket(type=socket.SOCK_DGRAM) as udp:
            tcp.bind((HOST, 0))
            port = tcp.getsockname()[1]
            if port == ingress:
                continue
            try:
                udp.bind((HOST, port))
                return port
            except OSError as e:
                if e.errno != errno.EADDRINUSE:
                    raise
    raise AssertionError("no free loopback port for both TCP and UDP")


def shared_listener(f):
    for index, expected in enumerate(PROTOCOLS):
        port = shared_port(f.ports["ingress"])
        addr = f"{HOST}:{port}"
        with f.cloud(PROTOCOLS[index:], shared_addr=addr) as (cloud, log):
            # Do not let the first dial fall back just because Cloud is starting.
            def listening():
                assert cloud.poll() is None
                with socket.socket() as probe:
                    return probe.connect_ex((HOST, port)) == 0

            until(listening)
            for protocol in ("h2", "http/1.1"):
                # s_client may exit nonzero on EOF after successful negotiation.
                result = subprocess.run(["openssl", "s_client", "-connect", addr, "-alpn", protocol,
                                         "-CAfile", TMP / "server.crt", "-verify_return_error"],
                                        stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                        stderr=subprocess.STDOUT, timeout=6)
                assert f"ALPN protocol: {protocol}".encode() in result.stdout.splitlines()
            with f.gateway("auto", endpoints=dict.fromkeys(PROTOCOLS, addr)):
                f.ready(log, expected)
                assert log.read_text().count("online credential=") == 1
        print("PASS shared port HTTPS and automatic selection of", expected, flush=True)


def upgrade(f):
    from network_faults import udp_relay
    with f.cloud(["quic", "wss"]) as (cloud, log), udp_relay((HOST, f.ports["quic"])) as (port, enable):
        endpoints = {"quic": f"{HOST}:{port}", "wss": f.addr("wss")}
        with f.gateway("auto", endpoints=endpoints) as (gw, gwlog):
            f.ready(log, "wss")
            start = time.monotonic()
            old = re.search(r"transport=wss session=(\S+)", log.read_text())[1]
            stream = http.client.HTTPConnection(HOST, f.ports["ingress"], timeout=230)
            try:
                stream.request("GET", "/proxy/echo/events", headers=HEADER)
                response = stream.getresponse()
                assert response.status == 200 and response.readline() == b"data: before\n"
                enable.set()
                print("WSS stream open, restored UDP, waiting for three 60s probes", flush=True)

                def upgraded():
                    assert cloud.poll() is None and gw.poll() is None
                    assert f"offline session={old}" not in log.read_text()
                    return "online transport=quic session=" in gwlog.read_text()

                until(upgraded, timeout=210)
                elapsed = time.monotonic() - start
                assert elapsed >= 178, f"premature switch after {elapsed:.2f}s"
                f.ready(log, "quic")
                assert f"offline session={old}" not in log.read_text()
                f.upstream.release.set()
                assert response.read() == b"\ndata: after\n\n"
            finally:
                f.upstream.release.set()
                stream.close()
            until(lambda: f"offline session={old}" in log.read_text())
            assert f.post() == (200, b"hello")
            assert log.read_text().count("online credential=") == 2
            print(f"PASS WSS -> QUIC in {elapsed:.2f}s, existing SSE finished before WSS closed", flush=True)


def run(f):
    shared_listener(f)
    for p in PROTOCOLS:
        with f.cloud([p]) as (_, log), f.gateway(p):
            f.ready(log, p)
            blob = os.urandom(2 * 1024 * 1024)
            assert f.post(data=blob) == (200, blob)
            f.multiplex()
            assert f.post("/proxy/echo/applied", headers={"Idempotency-Key": "demo"})[0] == 502
            assert f.upstream.applied == 1, "upstream write was replayed"
            assert f.post("/proxy/missing/")[0] == 404
            assert f.post()[0] == 200
            assert log.read_text().count("online credential=") == 1
        print("PASS", p, "round trip, 20 streams, cancellation, unknown service", flush=True)
    for p in ("tcp", "wss"):
        with f.cloud([p]) as (_, log), f.gateway("auto"):
            f.ready(log, p)
        print("PASS automatic fallback to", p, flush=True)
    with f.cloud(["tcp"]) as (old, old_log), f.gateway("tcp") as (gw, gwlog):
        f.ready(old_log, "tcp")
        f.upstream.reset()
        held = http.client.HTTPConnection(HOST, f.ports["ingress"], timeout=5)
        held.request("GET", "/proxy/echo/hold", headers=HEADER)
        assert f.upstream.entered.wait(5)
        old.kill()
        old.wait()
        try:
            held.getresponse()
            raise AssertionError("old stream survived cloud exit")
        except (http.client.RemoteDisconnected, ConnectionResetError):
            pass
        finally:
            held.close()
        until(lambda: "Last connection error=tcp:" in gwlog.read_text())
        with f.cloud(["tcp"]) as (_, new_log):
            f.ready(new_log, "tcp")
            assert gw.poll() is None
            session = r"session=(\S+)"
            assert re.search(session, old_log.read_text())[1] != re.search(session, new_log.read_text())[1]
            gw.send_signal(signal.SIGINT)
            assert gw.wait(timeout=5) == 0
            output = gwlog.read_text()
            assert "Cloud tunnel disconnected unexpectedly" in output and output.count("online transport=tcp") == 2
            assert "Received Ctrl-C" in output and "Gateway exited" in output
            assert "Connecting to Cloud tunnel transport=" not in output and "Upstream response service=" not in output
    print("PASS reconnect and default Gateway lifecycle logs", flush=True)
    with f.cloud(["tcp"]) as (_, log), f.gateway("tcp") as (first, _):
        f.ready(log, "tcp")
        with f.gateway("tcp"):
            until(lambda: log.read_text().count("online credential=") == 2)
            first.terminate()
            first.wait(timeout=5)
            until(lambda: "offline session=" in log.read_text())
            assert f.post() == (200, b"hello")
    print("PASS old session cleanup preserves replacement", flush=True)
    for p in PROTOCOLS:
        with f.cloud([p]) as (_, log):
            for ca, key in (("untrusted", "valid"), ("server", "invalid")):
                with f.gateway(p, ca, key) as (gw, gwlog):
                    assert gw.wait(timeout=12) != 0
                    assert "gateway authentication" in gwlog.read_text()
                assert "online credential=" not in log.read_text()
                assert f.post()[0] == 503
        print("PASS", p, "reject wrong CA and device credential", flush=True)


if __name__ == "__main__":
    certificate("server")
    certificate("untrusted")
    digest = secret("valid")
    secret("invalid")
    with Upstream((HOST, 0), Echo) as upstream:
        upstream.reset()
        threading.Thread(target=upstream.serve_forever, daemon=True).start()
        try:
            f = Fixture(upstream, digest)
            if sys.argv[2:] == ["--network"]:
                from network_faults import run_faults
                run_faults(f, until)
            elif sys.argv[2:] == ["--upgrade"]:
                upgrade(f)
            elif sys.argv[2:]:
                raise SystemExit("usage: run.sh [--network|--upgrade]")
            else:
                run(f)
        finally:
            upstream.shutdown()
