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
AGENT_DIST = os.getenv("SPACE_TEST_AGENT_DIST")


class Static(SimpleHTTPRequestHandler):
    def __init__(self, *args):
        super().__init__(*args, directory=PLATFORM / "frontend/dist")

    def do_GET(self):
        if not self.path.startswith("/assets/"):
            self.path = "/index.html"
        super().do_GET()

    def log_message(self, *args):
        pass


class Agent(SimpleHTTPRequestHandler):
    """Real production module, disposable sharing API. A code proof works once."""
    proof = "v1:abc:+/=="

    def __init__(self, *args):
        super().__init__(*args, directory=AGENT_DIST)

    def reply(self, value, status=200):
        assert not self.headers.get("Cookie") and not self.headers.get("Authorization")
        body = json.dumps(value).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path.startswith("/modules/"):
            return super().do_GET()
        if self.path.startswith("/api/v1/bot/"):
            # The signed-in Platform shell also probes the Agent companion.
            assert self.headers.get("X-Aithru-User-Id")
            return self.reply({"data": []})
        if not self.path.startswith("/shared/api/"):
            return self.send_error(404)
        assert self.path.startswith("/shared/api/threads/")
        resource = self.path.rsplit("/", 1)[1]
        member = self.headers.get("X-Aithru-User-Id")
        if resource == "with_code":
            assert not member
            if self.headers.get("X-Agent-Access-Proof") != self.proof or self.server.revoked:
                return self.reply({"error":{"code":"AITHRU_SHARE_CODE_REQUIRED"}}, 403)
            self.server.revoked = True
        self.reply({"id":resource, "title":"Member view" if member else "Visitor view",
                    "messages":[{"id":"message","role":"assistant","text":"Authorized conversation text"}]})

    def do_POST(self):
        assert self.path == "/shared/api/threads/with_code/verify-code"
        assert not self.headers.get("X-Aithru-User-Id")
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if body == {"code":"ABCD"}:
            return self.reply({"accessProof":self.proof, "expiresAt":"2099-01-01T00:00:00Z"})
        self.reply({"error":{"code":"AITHRU_SHARE_CODE_INVALID"}}, 403)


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
            except (requests.ConnectionError, requests.Timeout):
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
                        PORT=ports[offset], AITHRU_DB_USERNAME=user, AITHRU_MODULE_APPS="agent" if AGENT_DIST else "",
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
        if AGENT_DIST and name == "west":
            agent = ThreadingHTTPServer((HOST, 0), Agent)
            agent.revoked = False
            stack.callback(agent.server_close)
            threading.Thread(target=agent.serve_forever, daemon=True).start()
            stack.callback(agent.shutdown)
            subprocess.run(["psql", "-h", HOST, "-d", local, "-X", "-v", "ON_ERROR_STOP=1",
                            "-v", f"endpoint=http://{HOST}:{agent.server_port}", "-v",
                            "manifest="+(Path(AGENT_DIST)/"manifest.json").read_text()], text=True, check=True, input="""
                INSERT INTO app_application(id,"key",name,status,app_type,integration_mode,gateway_endpoint,sort_order,created_at,updated_at)
                VALUES('fixture-agent','agent','Agent','active','internal','module',:'endpoint',1,now(),now());
                INSERT INTO app_manifest_version(id,app_id,version,manifest_hash,manifest_json,status,created_at)
                VALUES('fixture-agent-v1','fixture-agent','1','fixture',:'manifest','active',now());
            """)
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
                             GATEWAY_MANAGEMENT_HOST=management, GATEWAY_ALLOW_LOOPBACK_APPS="true" if AGENT_DIST else "false")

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
