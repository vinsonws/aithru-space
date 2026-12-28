"""Run on a disposable Linux Docker daemon with free loopback ports 80 and 18081.

Build Platform's boot jar first. Use the release Gateway binary, production
entrypoint and the Compose network aliases. No bind mounts, Cloud, external
databases or user credentials. Images are pulled only if missing.
"""
from contextlib import ExitStack
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[2]
PLATFORM = ROOT.parent / "aithru-platform"
GATEWAY = ROOT / "gateway/deploy/compose"
PYTHON = "python:3.13-alpine"


def docker(*args, script=None, env=None):
    return subprocess.check_output(["docker", *args], input=script, text=True, env=env).strip()


def config(*files):
    args = ["compose", "--env-file", os.devnull]
    for file in files:
        args.extend(["-f", file])
    env = {k: v for k, v in os.environ.items() if k.startswith("DOCKER_") or k in ("HOME", "PATH")}
    return json.loads(docker(*args, "config", "--format", "json", env=env))


def probe(network, script, *args):
    docker("run", "--rm", "-i", "--network", network, PYTHON, "python", "-", *args, script=script)


def suite(stack, tmp):
    platform = config(PLATFORM / "deploy/compose/docker-compose.yml")
    gateway = config(GATEWAY / "docker-compose.yml", GATEWAY / "docker-compose.management.yml")
    assert platform["networks"]["management"]["internal"]
    assert platform["networks"]["management"]["name"] == gateway["networks"]["management"]["name"]
    assert gateway["networks"]["management"]["external"]
    assert "management" not in config(GATEWAY / "docker-compose.yml")["networks"]
    service = gateway["services"]["gateway"]
    assert [(p["published"], p["target"]) for p in service["ports"]] == [("80", 18088)]
    assert platform["services"]["platform"]["ports"][0]["host_ip"] == "127.0.0.1"
    peer, = platform["services"]["platform"]["networks"]["management"]["aliases"]
    alias, = service["networks"]["management"]["aliases"]
    prefix = "space-check-" + secrets.token_hex(5)
    arch = docker("version", "--format", "{{.Server.Arch}}")
    binary = tmp / "space-gateway"
    subprocess.run(["go", "build", "-o", binary, "./gateway"], cwd=ROOT, check=True,
                   env=dict(os.environ, GOOS="linux", GOARCH=arch, CGO_ENABLED="0"))
    jar, = (PLATFORM / "backend/target").glob("*.jar")

    def network(name, *options):
        net = prefix + name
        docker("network", "create", *options, net)
        stack.callback(docker, "network", "rm", net)
        return net

    business = network("-business")
    management = network("-management", "--internal")
    apps = network("-apps")
    api = docker("create", "--network", business, "--network-alias", "aithru-platform",
                 "-e", "AITHRU_SPACE_GATEWAY_PEER="+alias, "-e", "SPRING_PROFILES_ACTIVE=dev", "-e", "PORT=80",
                 "eclipse-temurin:21-jre-alpine", "java", "-jar", "/platform.jar")
    stack.callback(docker, "rm", "-f", api)
    docker("network", "connect", "--alias", peer, management, api)
    docker("cp", jar, api + ":/platform.jar")
    docker("start", api)
    password = "Tmp!" + secrets.token_hex(12)
    probe(business, """
import json,sys,time,urllib.request as u
base = "http://aithru-platform/api/system/bootstrap/"
for _ in range(80):
    try:
        with u.urlopen(base+"status",timeout=2): break
    except OSError: time.sleep(.5)
else: raise TimeoutError("Platform startup")
data = dict(organizationName="LAN",organizationSlug="lan",adminEmail="test@example.com",
            adminPassword=sys.stdin.read(),adminDisplayName="Admin")
with u.urlopen(u.Request(base+"init",json.dumps(data).encode(),{"Content-Type":"application/json"})): pass
""".replace("sys.stdin.read()", repr(password)))
    for port, connected in [(80, True), (18081, True), (18081, False)]:
        with ExitStack() as phase:
            settings = service["environment"]
            env = ["-e", "GATEWAY_HTTP_PORT="+str(port)]
            for key in ["GATEWAY_PLATFORM_API_URL", "GATEWAY_PLATFORM_WEB_URL"] + (["GATEWAY_MANAGEMENT_HOST","GATEWAY_ORGANIZATION_URL"] if connected else []):
                env.extend(["-e", key+"="+settings[key]])
            relay = docker("create", "--network", business, "-p", f"127.0.0.1:{port}:18088",
                           *env, "alpine:3.23", "sh", "/entrypoint.sh")
            phase.callback(docker, "rm", "-f", relay)
            docker("network", "connect", apps, relay)
            if connected:
                docker("network", "connect", "--alias", alias, management, relay)
            docker("cp", binary, relay+":/usr/local/bin/space-gateway")
            docker("cp", ROOT / "gateway/deploy/entrypoint.sh", relay+":/entrypoint.sh")
            docker("start", relay)
            nets = json.loads(docker("inspect", "-f", "{{json .NetworkSettings.Networks}}", relay))
            if connected:
                ip = nets[management]["IPAddress"]
                probe("container:"+relay, """
import json,sys,urllib.request as u
with u.urlopen(sys.argv[1]+"/api/internal/gateway/organization",timeout=5) as response:
    assert json.load(response)["slug"]=="lan"
""",settings["GATEWAY_ORGANIZATION_URL"])
                probe(business, """
import urllib.request as u,urllib.error
try: u.urlopen("http://aithru-platform/api/internal/gateway/organization",timeout=5)
except urllib.error.HTTPError as e: assert e.code==403
else: raise AssertionError("business network reached private organization endpoint")
""")
                probe("container:"+api, """
import sys,json,socket,urllib.request as u
alias,ip=sys.argv[1:]
assert socket.gethostbyname_ex(alias)[2]==[ip]
with u.urlopen("http://"+alias+"/internal/cloud/status",timeout=5) as r:
    assert json.load(r)["online"] is False
""", alias, ip)
                probe("host", """
import sys,urllib.request as u,urllib.error
try: u.urlopen("http://"+sys.argv[1]+"/internal/cloud/status",timeout=3)
except urllib.error.HTTPError as e: assert e.code==404
except OSError: pass
else: raise AssertionError("host reached management")
""",ip)
                for net in [apps,business]:
                    probe(net, """
import socket,sys
for address in sys.argv[1:]:
    try: socket.create_connection((address,80),timeout=2)
    except OSError: continue
    raise AssertionError("unexpected management route from application network")
""", alias, ip, nets[net]["IPAddress"])
            probe("host", """
import json,sys,http.cookiejar,urllib.request as u,urllib.error
port,management = sys.argv[1:]
base = "http://127.0.0.1" + ("" if port=="80" else ":"+port)
client=u.build_opener(u.HTTPCookieProcessor(http.cookiejar.CookieJar()))
headers={"Origin":base,"Content-Type":"application/json"}
def call(path,body=None):
    req=u.Request(base+path,None if body is None else json.dumps(body).encode(),headers)
    with client.open(req,timeout=10) as r: return json.load(r)
with client.open(base+"/space/login",timeout=4) as page: assert b'id="identifier"' in page.read()
auth=call("/space/api/auth/session/login",dict(identifier="test@example.com",password=PASSWORD))
headers["X-Space-Generation"]=auth["generation"]
status=call("/space/api/admin/space")
assert status["online"] is False and ("diagnostics" in status)==(management=="True")
for path in ["/internal/cloud/status","/space/internal/cloud/status"]:
    try: call(path)
    except urllib.error.HTTPError as e: assert e.code==404
    else: raise AssertionError("management via LAN")
assert call("/space/api/auth/session/logout",{})["success"]
""".replace("PASSWORD",repr(password)), str(port), str(connected))
            print(f"PASS Docker LAN {port}, isolated management={connected}, Cloud offline", flush=True)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp, ExitStack() as stack:
        suite(stack, Path(tmp))
