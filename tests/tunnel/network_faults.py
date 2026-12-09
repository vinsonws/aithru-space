"""Local TCP fault injection. Both binaries keep running with production timers."""
import select
import socket
import socketserver
import threading
import time
from contextlib import contextmanager


class Relay(socketserver.BaseRequestHandler):
    def handle(self):
        with socket.create_connection(self.server.target, timeout=3) as upstream:
            upstream.settimeout(None)
            peers = {self.request: upstream, upstream: self.request}
            generation = self.server.generation
            try:
                while self.server.generation == generation:
                    if self.server.blackhole.is_set():
                        # Keep both sockets open without forwarding data or FIN.
                        time.sleep(0.03)
                        continue
                    readable, _, _ = select.select(list(peers), [], [], 0.05)
                    for src in readable:
                        data = src.recv(65536)
                        if not data:
                            return
                        peers[src].sendall(data)
            except (ConnectionError, OSError):
                return


@contextmanager
def relay(target):
    with socketserver.ThreadingTCPServer(("127.0.0.1", 0), Relay) as server:
        server.daemon_threads = True
        server.target = target
        server.blackhole = threading.Event()
        server.generation = 0
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            yield server
        finally:
            server.generation += 1
            server.shutdown()
            thread.join()


def run_faults(f, until):
    def cloud_listening():
        with socket.socket() as probe:
            return probe.connect_ex(("127.0.0.1", f.ports["tcp"])) == 0

    with f.cloud(["tcp", "wss"]) as (_, log), relay(("127.0.0.1", f.ports["tcp"])) as fault:
        until(cloud_listening)
        endpoints = {"tcp": f"127.0.0.1:{fault.server_address[1]}", "wss": f.addr("wss")}
        with f.gateway("auto", endpoints=endpoints) as (gw, _):
            f.ready(log, "tcp")
            fault.generation += 1
            until(lambda: log.read_text().count("transport=tcp session=") == 2)
            assert f.post() == (200, b"hello")
            start = time.monotonic()
            fault.generation += 1
            f.ready(log, "wss")
            assert log.read_text().count("transport=tcp session=") == 2
            assert gw.poll() is None
            print(f"PASS repeated TCP drops -> WSS API in {time.monotonic()-start:.2f}s", flush=True)

    with f.cloud(["tcp"]) as (_, log), relay(("127.0.0.1", f.ports["tcp"])) as fault:
        until(cloud_listening)
        with f.gateway("tcp", endpoints={"tcp": f"127.0.0.1:{fault.server_address[1]}"}) as (gw, _):
            f.ready(log, "tcp")
            start = time.monotonic()
            fault.blackhole.set()
            until(lambda: "offline session=" in log.read_text(), timeout=52)
            detected = time.monotonic() - start
            status, body = f.post()
            assert status == 503 and b"gateway_offline" in body
            restored = time.monotonic()
            fault.blackhole.clear()
            until(lambda: log.read_text().count("transport=tcp session=") == 2)
            assert f.post() == (200, b"hello")
            assert gw.poll() is None
            print(f"PASS silent TCP loss: detected {detected:.2f}s; "
                  f"path restored -> API {time.monotonic()-restored:.2f}s", flush=True)
