"""Exercise the release Cloud on a local Linux Docker daemon with Compose.

Uses a separate random project, a disposable PostgreSQL volume and a temporary
test certificate. Requires OpenSSL. Pass --gateway to also test the release Gateway entrypoint.
"""
import argparse
import time
import json
import os
from pathlib import Path
import secrets
import subprocess
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parents[2]
RUN = ROOT / "cloud/scripts/run.sh"


def suite(tmp, with_gateway):
    origin = "https://cloud:8443" if with_gateway else "https://localhost"
    project = "cloud-test-" + secrets.token_hex(8)
    env = {k: v for k, v in os.environ.items()
           if not k.startswith(("SPACE_", "CLOUD_", "COMPOSE_", "POSTGRES_", "PGPASSWORD"))}
    tls = tmp / "tls"
    tls.mkdir()
    tls.chmod(0o755)
    config = tmp / "cloud test.env"
    env.update(CLOUD_COMPOSE_ENV_FILE=str(config), COMPOSE_PROJECT_NAME=project)
    password, database = secrets.token_hex(20), secrets.token_hex(24)

    def configure(initial):
        config.write_text(f"""SPACE_PUBLIC_URL={origin}
CLOUD_BIND_ADDRESS=127.0.0.1
CLOUD_HTTPS_PORT=0
CLOUD_TLS_DIR='{tls}'
CLOUD_IMAGE={project}:test
CLOUD_DB_PASSWORD='{database}'
SPACE_ADMIN_LOGIN=operator
SPACE_ADMIN_PASSWORD='{password if initial else ""}'
""")
        config.chmod(0o600)

    def deploy(action, success=True):
        result = subprocess.run([RUN, action], env=env, cwd=tmp, text=True,
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        assert password not in result.stdout and database not in result.stdout
        assert (result.returncode == 0) == success, result.stdout[-1000:]
        return result.stdout

    def docker(*args, data=None):
        return subprocess.check_output(["docker", *args], env=env, text=True, input=data).strip()

    def container(name):
        items = docker("ps", "-q", "--filter", f"label=com.docker.compose.project={project}",
                       "--filter", f"label=com.docker.compose.service={name}").splitlines()
        assert len(items) == 1, name
        return items[0]

    def check(creating):
        cloud = container("cloud")
        assert not docker("port", container("postgres"))
        assert docker("port", cloud, "8443/tcp").startswith("127.0.0.1:")
        assert docker("port", cloud, "8443/udp").startswith("127.0.0.1:")
        curl = ["exec", "-i", cloud, "curl", "-fsS", "--noproxy", "*",
                "--cacert", "/tls/fullchain.pem", "--connect-to", "::127.0.0.1:8443"]
        assert json.loads(docker(*curl, origin + "/api/health")) == {"cloud": "ready"}
        assert "预约演示" in docker(*curl, origin + "/")
        assert "123456" not in docker(*curl, origin + "/admin/login")
        if creating:
            docker(*curl, "-H", "Origin: " + origin, "--json", "@-", origin + "/api/demo",
                   data=json.dumps({"email": "cloud@example.com"}))
        result = docker(*curl, "-H", "Origin: " + origin, "--json", "@-", "-c", "-",
                        origin + "/api/admin/login",
                        data=json.dumps({"login": "operator", "password": password}))
        token, = [line.split("\t")[-1] for line in result.splitlines() if "\t__Host-space-admin\t" in line]
        demos = docker(*curl, "-K", "-", origin + "/api/admin/demos",
                       data=f'cookie = "__Host-space-admin={token}"\n')
        assert [item["email"] for item in json.loads(demos)] == ["cloud@example.com"]

        return curl, token

    def test_gateway(curl, token):
        def admin(path, body=None):
            config = f'cookie = "__Host-space-admin={token}"\n'
            if body is not None:
                config += "json = " + json.dumps(json.dumps(body)) + "\n"
            raw = docker(*curl, "-H", "Origin: " + origin, "-K", "-",
                         origin + "/api/admin/" + path, data=config)
            return json.loads(raw) if raw else None

        image = project + ":gateway"
        docker("build", "-q", "-t", image, "-f", ROOT / "gateway/Dockerfile", ROOT)
        state = tmp / "state"
        state.mkdir(mode=0o700)
        (state / "ca.pem").write_bytes((tls / "fullchain.pem").read_bytes())
        admin("organizations", {"Org":"east"})
        code = admin("grants", {"Org":"east", "Purpose":"activate"})["code"]
        grant = state / "registration-code"
        grant.touch(mode=0o600)
        grant.write_text(code)

        def run(expected, *overrides):
            name = docker("run", "-d", "--network", project + "_default",
                          "--user", f"{os.getuid()}:{os.getgid()}",
                          "-e", "GATEWAY_CLOUD_URL=" + origin,
                          "-e", "GATEWAY_PLATFORM_WEB_URL=http://platform:80",
                          "-v", f"{state}:/var/lib/aithru-gateway", *overrides, image)
            try:
                for _ in range(60):
                    snapshot = admin("state")
                    if snapshot["online"]:
                        identity = json.loads((state / "identity.json").read_text())
                        assert identity["Org"] == "east" and not grant.exists()
                        assert snapshot["online"] == {identity["Binding"]:identity["ID"]}
                        assert snapshot["protocols"] == {identity["Binding"]:expected}
                        assert code not in docker("inspect", name)
                        logs = subprocess.check_output(["docker", "logs", name], env=env, text=True, stderr=subprocess.STDOUT)
                        assert code not in logs and identity["Secret"] not in logs
                        return identity["ID"]
                    time.sleep(.25)
                raise AssertionError("release Gateway did not register")
            finally:
                # Allow QUIC to send CONNECTION_CLOSE before removing the container.
                docker("stop", "-t", "5", name)
                docker("rm", "-f", name)
        # Minimal private Platform contract fixture on the disposable Compose network.
        fixture = docker("run", "-d", "--network", project+"_default", "--network-alias", "platform",
                         "python:3.13-alpine", "python", "-c", """
from http.server import BaseHTTPRequestHandler, HTTPServer
class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != '/api/internal/gateway/organization':
            self.send_error(404)
            return
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b'{"id":"org_previous","name":"East","slug":"east"}')
HTTPServer(('',80),Handler).serve_forever()
""")
        try:
            before = run("quic")
            for expected, overrides in (
                ("tcp", ("-e", "GATEWAY_CLOUD_QUIC=127.0.0.1:1")),
                ("wss", ("-e", "GATEWAY_CLOUD_TRANSPORT=wss")),
            ):
                for _ in range(40):
                    if not admin("state")["online"]:
                        break
                    time.sleep(.25)
                assert not admin("state")["online"]
                assert before == run(expected, *overrides)
            print("PASS release Gateway enrollment, QUIC, TCP fallback, pinned WSS and persistent restart")
        finally:
            docker("rm","-f",fixture)
            docker("image", "rm", image)

    configure(True)
    assert "fullchain.pem" in deploy("up", success=False)
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
                    "-keyout", tls / "privkey.pem", "-out", tls / "fullchain.pem", "-subj", "/CN=localhost",
                    "-addext", "subjectAltName=DNS:localhost,DNS:cloud"], check=True, stderr=subprocess.DEVNULL)
    # The disposable key is inside a private temp directory, mounted read-only.
    for pem in tls.glob("*.pem"):
        pem.chmod(0o644)
    try:
        configure(False)
        deploy("up", success=False)
        configure(True)
        deploy("up")
        check(True)
        configure(False)
        deploy("up")
        check(False)
        deploy("down")
        assert docker("volume", "ls", "-q", "--filter", f"label=com.docker.compose.project={project}")
        deploy("up")
        curl, token = check(False)
        print("PASS standalone Cloud, HTTPS, administrator bootstrap, restart and PostgreSQL persistence")
        if with_gateway:
            test_gateway(curl, token)
    finally:
        deploy("down")
        if docker("volume", "ls", "-q", "--filter", f"label=com.docker.compose.project={project}"):
            docker("volume", "rm", project + "_pgdata")
        if docker("images", "-q", project + ":test"):
            docker("image", "rm", project + ":test")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--gateway", action="store_true")
    with TemporaryDirectory() as directory:
        suite(Path(directory).resolve(), parser.parse_args().gateway)
