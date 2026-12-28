"""Run after packaging the sibling Platform jar and building its frontend.

Uses three disposable local PostgreSQL databases and real Cloud, Gateway,
Platform and Chromium. All listeners bind to loopback. No Docker required.
"""
import getpass
import os
import secrets
import socket
import subprocess
import threading
import time
from contextlib import ExitStack
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from tempfile import TemporaryDirectory

import requests

ROOT = Path(__file__).resolve().parents[2]
PLATFORM = ROOT.parent / "aithru-platform"
HOST = "127.0.0.1"


class Static(SimpleHTTPRequestHandler):
    def __init__(self, *args):
        super().__init__(*args, directory=PLATFORM / "frontend/dist")

    def do_GET(self):
        if not self.path.startswith("/assets/"):
            self.path = "/index.html"
        super().do_GET()

    def log_message(self, *args):
        pass


def stop(p):
    if p.poll() is None:
        p.terminate()
        try:
            p.wait(12)
        except subprocess.TimeoutExpired:
            p.kill()
            p.wait()


def suite(stack, tmp):
    def run(*args):
        subprocess.run(args, cwd=ROOT, check=True)

    def database():
        name = "space_test_" + secrets.token_hex(8)
        run("createdb", "-h", HOST, name)
        stack.callback(run, "dropdb", "-h", HOST, name)
        return name

    def start(name, args, **env):
        log = stack.enter_context((tmp / (name + ".log")).open("w"))
        p = subprocess.Popen(args, cwd=tmp, env=dict(os.environ, **env), stdout=log, stderr=log)
        stack.callback(stop, p)
        return p

    jar, = (PLATFORM / "backend/target").glob("*.jar")
    assert (PLATFORM / "frontend/dist/index.html").exists()
    for binary, package in (("cloud", "./cloud/backend"), ("gateway", "./gateway")):
        run("go", "build", "-o", tmp / binary, package)
    with ExitStack() as reserved:
        ports = []
        for _ in range(7):
            s = reserved.enter_context(socket.socket())
            s.bind((HOST, 0))
            ports.append(str(s.getsockname()[1]))
    cloud = HOST + ":" + ports[0]
    web = ThreadingHTTPServer((HOST, 0), Static)
    stack.callback(web.server_close)
    threading.Thread(target=web.serve_forever, daemon=True).start()
    stack.callback(web.shutdown)
    domain = "https://" + cloud
    cert = str(tmp / "cert.pem")
    key = tmp / "key.pem"
    run("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
        "-keyout", key, "-out", cert, "-subj", "/CN=localhost",
        "-addext", "subjectAltName=IP:127.0.0.1,DNS:localhost")
    public = database()
    user = getpass.getuser()
    password = "Test!" + secrets.token_hex(12)
    cloud_server = start("cloud", [tmp / "cloud", "-wss", cloud, "-cert", cert, "-key", key],
                         SPACE_ADMIN_LOGIN="testadmin", SPACE_ADMIN_PASSWORD=password,
                         SPACE_PUBLIC_URL=domain, SPACE_DATABASE_URL=f"postgres://{user}@{HOST}/{public}?sslmode=disable")
    client = requests.Session()
    client.trust_env = False
    client.verify = cert

    def wait(process, url, ready=lambda r: r.ok):
        for _ in range(300):
            assert process.poll() is None, url
            try:
                if ready(client.get(url, timeout=2)):
                    return
            except requests.ConnectionError:
                pass
            time.sleep(.2)
        raise TimeoutError(url)

    wait(cloud_server, domain + "/login")
    def admin(path, **payload):
        response = client.post(domain + "/api/admin/" + path, timeout=10,
                               headers={"Origin": domain}, json=payload)
        response.raise_for_status()
        return response

    admin("login", login="testadmin", password=password)

    def organization(name, offset, login_password):
        api, management, lan = [HOST + ":" + port for port in ports[offset:offset+3]]
        local = database()
        backend = start(name+"-platform", ["java", "-Xmx384m", "-XX:ActiveProcessorCount=2",
                        "-jar", jar, "--server.address="+HOST, "--aithru.space.gateway=http://"+management],
                        PORT=ports[offset], AITHRU_DB_USERNAME=user,
                        AITHRU_DB_URL=f"jdbc:postgresql://{HOST}:5432/{local}",
                        AITHRU_KEY_ENCRYPTION_SECRET=secrets.token_hex(32))
        wait(backend, "http://"+api+"/api/system/bootstrap/status")
        client.post("http://"+api+"/api/system/bootstrap/init", timeout=15, json=dict(
            organizationName=name.title(), organizationSlug=name, adminEmail="admin@example.com",
            adminPassword=login_password, adminDisplayName="Test")).raise_for_status()
        org = subprocess.check_output(["psql", "-h", HOST, "-d", local, "-XAtc",
                                       "select id from org_organization"], text=True).strip()
        admin("organizations", Org=name, Name=name.title())
        code = tmp / (name+"-code")
        code.write_text(admin("grants", Org=name, Gateway=name, LocalOrg=org, Purpose="activate").json()["code"])
        gateway = start(name+"-gateway", [tmp / "gateway", "-wss", cloud, "-cloud-url", domain,
                        "-org", name, "-gateway-id", name, "-identity-file", tmp / (name+"-identity"),
                        "-registration-code-file", code, "-ca", cert, "-listen", lan, "-ip-site", "platform"],
                        GATEWAY_PLATFORM_API_URL="http://"+api,
                        GATEWAY_PLATFORM_WEB_URL=f"http://{HOST}:{web.server_port}",
                        GATEWAY_MANAGEMENT_HOST=management)
        wait(gateway, "http://"+management+"/internal/cloud/status", lambda r: r.json()["online"])
        return "http://"+lan

    east = organization("east", 1, password)
    west_password = "Test!" + secrets.token_hex(12)
    west = organization("west", 4, west_password)
    subprocess.run(["node", ROOT / "tests/access/workspace.cjs"], cwd=PLATFORM / "frontend",
                   env=dict(os.environ, SPACE_TEST_CLOUD=domain, SPACE_TEST_LAN=east,
                            SPACE_TEST_WEST=west, SPACE_TEST_WEST_PASSWORD=west_password,
                            SPACE_TEST_PASSWORD=password), check=True, timeout=150)


if __name__ == "__main__":
    with TemporaryDirectory() as directory, ExitStack() as stack:
        suite(stack, Path(directory))
