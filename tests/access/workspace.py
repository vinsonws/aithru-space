"""Run after packaging the sibling Platform jar and building its frontend.

Uses three disposable local PostgreSQL databases and real Cloud, Gateway,
Platform and Chromium. All listeners bind to loopback. No Docker required.
"""
import getpass
import json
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
        secret = secrets.token_hex(32)
        def launch_backend(binary, label):
            return start(name+label, ["java", "-Xmx384m", "-XX:ActiveProcessorCount=2",
                        "-jar", binary, "--server.address="+HOST, "--aithru.space.gateway=http://"+management],
                        PORT=ports[offset], AITHRU_DB_USERNAME=user,
                        AITHRU_DB_URL=f"jdbc:postgresql://{HOST}:5432/{local}",
                        AITHRU_KEY_ENCRYPTION_SECRET=secret)
        previous_jar = os.getenv("SPACE_PREVIOUS_PLATFORM_JAR") if name=="west" else None
        backend = launch_backend(previous_jar or jar, "-platform")
        wait(backend, "http://"+api+"/api/system/bootstrap/status")
        client.post("http://"+api+"/api/system/bootstrap/init", timeout=15, json=dict(
            organizationName=name.title(), organizationSlug="tokyo" if name=="west" else name, adminEmail="admin@example.com",
            adminPassword=login_password, adminDisplayName="Test")).raise_for_status()
        org = subprocess.check_output(["psql", "-h", HOST, "-d", local, "-XAtc",
                                       "select id from org_organization"], text=True).strip()
        def identities(db=local):
            return subprocess.check_output(["psql","-h",HOST,"-d",db,"-XAtc",
                "select o.id,o.slug,o.name,m.user_id,m.status from org_organization o join org_member m on o.id=m.org_id order by m.user_id"])
        original=identities()
        if previous_jar:
            stop(backend)
            backup=tmp/"previous.dump"
            run("pg_dump","-h",HOST,"-Fc","-f",backup,local)
            restored=database()
            run("pg_restore","-h",HOST,"--exit-on-error","-d",restored,backup)
            assert identities(restored)==original
            print("PASS previous Platform PostgreSQL backup restored to an isolated database")
            backend=launch_backend(jar,"-upgraded")
            wait(backend, "http://"+api+"/api/system/bootstrap/status")
            assert identities()==original and org.encode() in original
            print("PASS previous Platform database upgraded in place, organization and membership preserved")
        admin("organizations", Org=name, Name=name.title())
        def register(previous=None):
            label = name + ("-new" if previous else "")
            code = tmp / (label+"-code")
            status = "http://"+management+"/internal/cloud/status"
            identity = tmp / (label+"-identity")

            def launch_gateway(fresh):
                args=[tmp/"gateway","-cloud-url",domain,"-identity-file",identity,
                      "-ca",cert,"-listen",lan,"-ip-site","platform"]
                if fresh:
                    code.touch(mode=0o600)
                    code.write_text(admin("grants", Org=name, Purpose="activate",
                                          ReplacesID=previous or "").json()["code"])
                    args.extend(["-registration-code-file",code])
                return start(label+"-gateway",args,GATEWAY_PLATFORM_API_URL="http://"+api,
                             GATEWAY_PLATFORM_WEB_URL=f"http://{HOST}:{web.server_port}",
                             GATEWAY_MANAGEMENT_HOST=management)

            def decide(action):
                wait(gateway,status,lambda r:r.json().get("connection")=="pairing")
                assert code.exists() and not identity.exists()
                subprocess.run(["node", ROOT/"tests/access/workspace.cjs","--pair",action],
                        cwd=PLATFORM/"frontend",check=True,timeout=45,
                        env=dict(os.environ,SPACE_TEST_LAN="http://"+lan,
                                 SPACE_TEST_PASSWORD=login_password,SPACE_TEST_ORG=name))

            gateway=launch_gateway(True)
            if name=="west":
                decide("cancel")
                wait(gateway,status,lambda r:r.json().get("connection")=="pairing_cancelled")
                assert not code.exists() and not identity.exists()
                stop(gateway)
                gateway=launch_gateway(True)
            if name=="west" or previous:
                decide("confirm")
            wait(gateway, status, lambda r: r.json()["online"])
            saved=json.loads((tmp/(label+"-identity")).read_text())
            assert saved["LocalID"]==org and saved["Approval"]==("administrator" if name=="west" or previous else "matched")
            assert org not in client.get(domain+"/api/admin/state",timeout=5).text
            assert identities()==original
            binding = client.get(status, timeout=5).json()["binding"]
            assert binding and binding != previous and not code.exists()
            if name=="west":
                stop(gateway)
                gateway=launch_gateway(False)
                wait(gateway,status,lambda r:r.json()["online"])
                assert client.get(status,timeout=5).json()["binding"]==binding
                assert json.loads(identity.read_text())==saved
                print("PASS restart without code or repeated approval on upgraded Platform")
            return gateway, binding
        gateway, binding = register()

        def replace():
            stop(gateway)
            register(binding)

        return "http://"+lan, replace

    east, replace_east = organization("east", 1, password)
    west_password = "Test!" + secrets.token_hex(12)
    west, _ = organization("west", 4, west_password)

    def browser(*args):
        subprocess.run(["node", ROOT / "tests/access/workspace.cjs", *args], cwd=PLATFORM / "frontend",
                       env=dict(os.environ, SPACE_TEST_CLOUD=domain, SPACE_TEST_LAN=east,
                                SPACE_TEST_WEST=west, SPACE_TEST_WEST_PASSWORD=west_password,
                                SPACE_TEST_PASSWORD=password), check=True, timeout=150)

    browser()
    replace_east()
    browser("--replacement")


if __name__ == "__main__":
    with TemporaryDirectory() as directory, ExitStack() as stack:
        suite(stack, Path(directory))
