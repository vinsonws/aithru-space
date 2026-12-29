"""Start an isolated PostgreSQL, shipping Cloud/Gateway and a Platform contract fixture."""
from datetime import datetime, timedelta, timezone
import base64
import concurrent.futures
import hashlib
import http.cookiejar
import json
import os
from pathlib import Path
import socket
import signal
import ssl
import subprocess
import tempfile
import threading
import time
from contextlib import ExitStack
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.error import HTTPError, URLError
from urllib.request import Request, build_opener, HTTPSHandler, HTTPCookieProcessor, ProxyHandler
import uuid

ROOT = Path(__file__).resolve().parents[2]


def until(fn, seconds=20):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        try:
            value = fn()
            if value:
                return value
        except (OSError, URLError):
            pass
        time.sleep(.08)
    raise AssertionError("condition did not become true")


def stop(p):
    if p.poll() is None:
        p.terminate()
        p.wait(timeout=15)


class Platform(BaseHTTPRequestHandler):
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        if self.path.startswith("/api/internal/gateway/"):
            assert self.headers.get("Authorization") is None
        session = {"accessToken":"fixture-access","sessionId":"s1","user":{"id":"u1","displayName":"测试成员"},"currentOrg":{"id":self.server.org_id}}
        if self.path == "/api/internal/gateway/sessions" and body.get("identifier") == "fixture-locked":
            self.answer({"error":{"code":"AITHRU_AUTH_LOGIN_LOCKED"}},status=401,retry=17)
        elif self.path == "/api/internal/gateway/sessions" and body == {"identifier":"00127","password":"fixture-password"}:
            if self.headers.get("X-Space-Entry")=="public" and self.server.slug=="west":
                session["currentOrg"]["id"]="local-east" # wrong upstream result
            self.answer({**session,"refreshToken":"fixture-refresh"})
        elif self.path == "/api/internal/gateway/sessions/restore" and body == {} and not self.headers.get("Cookie") and self.headers.get("X-Aithru-Session") == "a"*43:
            failure = getattr(self.server,"restore_failure",None)
            if failure:
                self.answer({"error":{"code":failure}}, status=403)
                return
            self.answer(session)
        elif self.path == "/api/internal/gateway/sessions/activity":
            assert self.headers.get("X-Aithru-Session") == "a"*43
            self.send_response(204)
            self.send_header("X-Aithru-Session-Expires-At","2099-01-02T00:00:00Z")
            self.end_headers()
        elif self.path == "/api/internal/gateway/sessions/logout":
            assert not body and self.headers.get("X-Aithru-Session") == "a"*43
            self.answer({"success": True})
        else:
            self.send_error(401)

    def do_GET(self):
        if self.path == "/":
            self.send_response(302)
            self.send_header("Location", f"http://127.0.0.1:{self.server.server_port}/login")
            self.end_headers()
        elif self.path == "/login":
            self.answer({"page":"Platform login"})
        elif self.path in ("/apps", "/sharing", "/assets/portal.js?v=123"):
            assert "__Host-space-" not in self.headers.get("Cookie","")
            content = b'<script src="/assets/portal.js?v=123"></script>' if self.path in ("/apps", "/sharing") else b"/* Platform bundle */"
            self.send_response(200)
            self.send_header("Content-Type","text/html" if self.path in ("/apps", "/sharing") else "text/javascript")
            self.send_header("Content-Length",str(len(content)))
            self.end_headers()
            self.wfile.write(content)
        elif self.path == "/apps/agent/shared/threads/t1":
            self.answer({"workspace":self.server.slug})
        elif self.path == "/api/portal/apps/reports/shared-entry?abi=1":
            assert not self.headers.get("Cookie") and not self.headers.get("X-Aithru-Portal-Session")
            self.answer({"appKey":"reports", "integrationMode":"wujie"})
        elif self.path == "/api/internal/gateway/organization":
            self.answer({"id":self.server.org_id,"name":"Local","slug":self.server.slug})
        elif self.path == "/api/internal/gateway/apps":
            self.answer({"complete":True,"count":1,"apps": [{"appKey": "reports", "endpoint": self.server.reports_url}]})
        elif self.path == "/api/internal/gateway/sessions/current":
            if self.headers.get("X-Aithru-Session") != "a"*43:
                self.answer({"error":{"code":"AITHRU_AUTH_INVALID_TOKEN"}}, status=401)
            else:
                self.answer({"publicRef":self.headers.get("X-Space-Session",""),"user":{"id":"u1"},"currentOrg":{"id":self.server.org_id},
                             "idleExpiresAt":"2099-01-01T00:00:00Z","absoluteExpiresAt":"2099-01-02T00:00:00Z"})
        elif self.path == "/api/system/bootstrap/status":
            self.answer({"initialized": True, "requiresAdminSetup": False})
        elif self.headers.get("X-Aithru-Portal-Session") != "a"*43 or self.headers.get("Authorization"):
            self.send_error(401)
        elif self.path == "/api/portal/transfer":
            self.send_response(206)
            self.send_header("Content-Range","bytes 2-5/6")
            self.send_header("ETag",'"v1"')
            self.end_headers()
            assert self.headers["Range"] == "bytes=2-5"
            assert self.headers["If-Range"] == '"v1"'
            self.wfile.write(b"cdef")
        elif self.path == "/api/portal/socket":
            assert self.headers.get("Upgrade","").lower()=="websocket"
            key = self.headers["Sec-WebSocket-Key"]+"258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
            self.protocol_version = "HTTP/1.1"
            self.send_response(101)
            self.send_header("Connection","Upgrade")
            self.send_header("Upgrade","websocket")
            self.send_header("Sec-WebSocket-Accept",base64.b64encode(hashlib.sha1(key.encode()).digest()).decode())
            self.end_headers()
            self.wfile.write(b"\x81\x02ok")
            self.wfile.flush()
            self.close_connection = True
            self.connection.settimeout(10)
            try:
                if self.rfile.read(1) == b"":
                    self.server.socket_closed.set()
            except ConnectionError:
                self.server.socket_closed.set()
        elif self.path == "/api/portal/stream":
            self.send_response(200)
            self.send_header("Content-Type","text/event-stream")
            self.end_headers()
            try:
                for _ in range(300):
                    self.wfile.write(b"data: running\n\n")
                    self.wfile.flush()
                    time.sleep(.05)
            except OSError:
                self.server.disconnected.set()
        elif self.path == "/api/me":
            self.answer({"id":"u1","displayName":"测试成员","currentOrgId":self.server.org_id,"sessionId":"s1"})
        elif self.path == "/api/portal/apps":
            self.answer([{"appName":"云盘"}])
        else:
            self.send_error(404)

    def answer(self, value, status=200, retry=None):
        raw = json.dumps(value).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        if retry is not None:
            self.send_header("Retry-After",str(retry))
        if self.path in ("/api/internal/gateway/sessions","/api/internal/gateway/sessions/restore"):
            self.send_header("X-Aithru-Session","a"*43)
            self.send_header("X-Aithru-Session-Expires-At","2099-01-01T00:00:00Z")
            self.send_header("Set-Cookie","AITHRU_REFRESH=fixture-refresh; Path=/api/auth; HttpOnly")
        self.send_header("Content-Length",str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def log_message(self, *args):
        pass


def suite():
    with ExitStack() as stack:
        tmp = Path(stack.enter_context(tempfile.TemporaryDirectory(prefix="space-access-")))
        with socket.socket() as sock:
            sock.bind(("127.0.0.1",0))
            port = sock.getsockname()[1]
        env = dict(os.environ, GATEWAY_ALLOW_LOOPBACK_APPS="true", SPACE_DEV_DIR=str(tmp), SPACE_DEV_PORT=str(port))
        def launch(args,label,process_env=None):
            log = stack.enter_context((tmp/(label+".log")).open("ab"))
            proc = subprocess.Popen(args,env=process_env or env,cwd=ROOT,stdout=log,stderr=log)
            stack.callback(stop,proc)
            return proc
        def openssl(*args):
            subprocess.run(["openssl",*args],cwd=tmp,check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        (tmp/"root.cnf").write_text("[req]\nprompt=no\ndistinguished_name=dn\nx509_extensions=ext\n[dn]\nCN=Space test CA\n[ext]\nbasicConstraints=critical,CA:TRUE\nkeyUsage=critical,keyCertSign,cRLSign\nsubjectKeyIdentifier=hash\n")
        openssl("req","-new","-x509","-nodes","-newkey","rsa:2048","-days","2","-config","root.cnf","-keyout","trust.key","-out","trust.crt")
        (tmp/"leaf.ext").write_text("subjectAltName=DNS:localhost,IP:127.0.0.1\nbasicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid\n")
        def renew_leaf():
            openssl("req","-new","-newkey","rsa:2048","-nodes","-subj","/CN=localhost","-keyout","next.key","-out","leaf.csr")
            openssl("x509","-req","-days","1","-in","leaf.csr","-CA","trust.crt","-CAkey","trust.key","-CAcreateserial","-extfile","leaf.ext","-out","next.crt")
            (tmp/"next.key").replace(tmp/"tls.key")
            (tmp/"next.crt").replace(tmp/"tls.crt")
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            gateway_port = sock.getsockname()[1]
        identity_tmp = tmp / "gateway-temp"
        identity_tmp.mkdir()
        runner_env = dict(env, GATEWAY_PLATFORM_WEB_URL="", GATEWAY_PLATFORM_API_URL="", SPACE_GATEWAY_DEV_PORT=str(gateway_port), TMPDIR=str(identity_tmp))
        runner_args = ["./gateway/scripts/run.sh", "dev"]
        first_runner = launch(runner_args, "auto-gateway-0", runner_env)
        local_client = build_opener(ProxyHandler({}), HTTPCookieProcessor(http.cookiejar.CookieJar()))
        def local_status():
            assert first_runner.poll() is None, (tmp / "auto-gateway-0.log").read_text()
            with local_client.open(f"http://localhost:{gateway_port}/api/health",timeout=2) as response:
                return json.load(response)["gateway"] == "running"
        until(local_status, seconds=60)
        # Cloud and its certificate appear after the Gateway listener is ready.
        renew_leaf()
        dev = launch(["./cloud/scripts/run.sh","dev"],"dev")
        context = ssl.create_default_context(cafile=str(tmp/"trust.crt"))
        origin=f"https://localhost:{port}"
        def browser():
            return build_opener(ProxyHandler({}),HTTPSHandler(context=context),HTTPCookieProcessor(http.cookiejar.CookieJar()))
        admin,member=browser(),browser()
        def req(client,path,data=None,want=200,retry=None):
            body=json.dumps(data).encode() if data is not None else None
            request=Request(origin+path,data=body,headers={"Content-Type":"application/json","Origin":origin})
            try:
                response=client.open(request,timeout=8)
            except HTTPError as error:
                response=error
            with response:
                raw=response.read()
                assert response.status==want,(path,want,response.status,raw[:120] if response.status>=400 else '')
                if retry is not None:
                    assert response.headers.get("Retry-After")==str(retry), "lost retry delay"
                if response.headers.get_content_type()=="application/json":
                    return json.loads(raw)
                return raw
        def admin_page():
            if dev.poll() is not None:
                raise RuntimeError((tmp/"dev.log").read_text()[-2000:])
            return req(admin,"/admin/login")
        page = until(admin_page, seconds=180)
        assert b'name="Login" value="admin"' in page and b'name="Password" value="123456"' in page
        login_page = req(member, "/login")
        assert b'123456' not in login_page and b'id="invitation"' in login_page and b'name="org"' not in login_page
        req(member,"/api/admin/state",want=401)
        req(admin,"/api/admin/login",{"Login":"admin","Password":"123456"},204)
        def portal_request(client,path,body=None,source=None,want=200,bearer=None):
            headers = {"Origin":source} if source else {}
            if body and source==origin: headers["X-Space-Generation"]=req(client,"/api/organizations")["generation"]
            if bearer: headers["Authorization"] = "Bearer "+bearer
            request = Request(origin+path, data=body, headers=headers)
            try:
                response = client.open(request, timeout=8)
            except HTTPError as error:
                response = error
            with response:
                assert response.status == want,(path,response.status,want)
                return response.read()
        with member.open(origin + "/space/apps") as anonymous_page:
            assert anonymous_page.url == origin + "/login"
        with member.open(Request(origin + "/space/login", method="HEAD")) as login:
            assert login.url == origin + "/login"
        req(member, "/proxy", want=404)
        req(member, "/_space/enter", want=404)
        share = "/apps/agent/shared/threads/t1"
        portal_request(member, "/o/east/space" + share, want=404)
        with member.open(origin + "/o/east/space/login?next=/o/east/space" + share) as login:
            html = login.read()
            assert b'data-target-org="east"' in html and b'data-next="/apps/agent/shared/threads/t1"' in html
        portal_request(member, "/space" + share, want=410)
        portal_request(member, "/space/api/auth/session/restore", b"{}", origin, 404)
        def enter_portal(client, org):
            workspace = "/o/" + org + "/space"
            with client.open(origin + "/space/apps") as page:
                assert page.url == origin + workspace + "/apps"
                assert b"/assets/portal.js" in page.read()
            assert portal_request(client,workspace+"/assets/portal.js?v=123") == b"/* Platform bundle */"
            with client.open(origin + workspace + "/api/portal/apps") as apps:
                assert apps.headers.get("X-Aithru-App-Paths") == workspace + "/apps/reports"
            portal_request(client,workspace+"/api/auth/session/restore",b"{}","https://other.invalid",403)
            restored = json.loads(portal_request(client,workspace+"/api/auth/session/restore",b"{}",origin))
            assert restored["user"]["id"] == "u1" and "accessToken" not in restored
        def db_value(sql):
            socket_dir=(tmp/"postgres/postmaster.pid").read_text().splitlines()[4]
            return subprocess.check_output(["psql","-XAt","-v","ON_ERROR_STOP=1","-h",socket_dir,"-p","5432","-U","space_dev","-d","space_test","-c",sql],text=True).strip()
        def login_member(client,org,want=204,temporary=False):
            req(client,"/api/auth/start",{"Org":org},403)
            code=uuid.uuid4().hex
            digest=hashlib.sha256(code.encode()).hexdigest()
            db_value(f"""INSERT INTO invitation(binding_id,version,digest,enabled,max_uses)
             SELECT b.id,1,'{digest}',true,1 FROM gateway_binding b JOIN organization o ON o.id=b.org_id
             WHERE o.org_code='{org}' AND b.state='active'
             ON CONFLICT(binding_id) DO UPDATE SET digest='{digest}',version=invitation.version+1,used_count=0""")
            req(client,"/api/organizations")
            item=req(client,"/api/organizations/preview",{"code":code})
            request = {"confirmation":item["confirmation"],"temporary":temporary}
            req(client,"/api/organizations/recover",request,409)
            req(client,"/api/organizations/confirm",request,204)
            # Emulate an interrupted confirmation response before cookie delivery.
            jar = next(h.cookiejar for h in client.handlers if hasattr(h, "cookiejar"))
            for ck in list(jar):
                if ck.name == "__Host-space-org-" + org:
                    jar.clear(ck.domain,ck.path,ck.name)
            req(client,"/api/organizations/recover",request,204)
            req(client,"/api/organizations/confirm",request,204)
            assert db_value(f"SELECT used_count FROM invitation WHERE digest='{digest}'") == "1"
            assert req(client,"/api/organizations")["current"]==""
            old=req(client,"/api/auth/start",{"org":org})
            # Preserve the exact old request cookies as if the first tab had
            # already constructed its request before a second tab started.
            stale=browser()
            stale_jar=next(h.cookiejar for h in stale.handlers if hasattr(h, "cookiejar"))
            for ck in jar:
                stale_jar.set_cookie(ck)
            token=req(client,"/api/auth/start",{"org":org})
            req(stale,"/api/auth/login",{"org":org,"attempt":old["attempt"],"Identifier":"00127","Password":"fixture-password"},401)
            if want==204 and temporary:
                locked=req(client,"/api/auth/login",{"org":org,"attempt":token["attempt"],
                    "Identifier":"fixture-locked","Password":"fixture-password"},429,retry=17)
                assert locked["error"]["code"]=="AITHRU_AUTH_LOGIN_LOCKED"
            req(client,"/api/auth/login",{"org":org,"attempt":token["attempt"],"Identifier":"00127","Password":"fixture-password"},want)
            if want==204:
                # No member cookie on the delayed request. A committed slot
                # still prevents creating a second login.
                req(stale,"/api/auth/start",{"org":org},409)
                # A delayed remove from before login has no member cookie.
                # It must not invalidate the grant now in use.
                req(stale,"/api/organizations/remove",{"org":org},409)
                # Recovering the original confirmation after first login must
                # not make a previously used grant "new" again.
                req(client,"/api/organizations/recover",request,204)
                assert not any(ck.name=="__Host-space-addition-"+org for ck in jar)
        def create_org(org,name=""):
            req(admin,"/api/admin/organizations",{"Org":org,"Name":name},204)
        def grant(org,purpose="activate",replaces=""):
            return req(admin,"/api/admin/grants",{"Org":org,"Purpose":purpose,"ReplacesID":replaces})["code"]
        def state():
            return req(admin,"/api/admin/state")
        # The public dev runner must create a different registered, online outlet on each start.
        upstream=ThreadingHTTPServer(("127.0.0.1",0),Platform)
        threading.Thread(target=upstream.serve_forever,daemon=True).start()
        stack.callback(upstream.server_close); stack.callback(upstream.shutdown)
        platform = f"platform=http://127.0.0.1:{upstream.server_port}"
        create_org("new-east", "Cloud 东区")
        new_org = next(o for o in state()["organizations"] if o["code"] == "new-east")
        class Reports(BaseHTTPRequestHandler):
            def shared(self):
                assert not self.headers.get("Cookie") and not self.headers.get("Authorization")
                actor = self.headers.get("X-Aithru-User-Id")
                if self.path == "/shared/api/member":
                    assert actor == "u1" and self.headers.get("X-Aithru-Org-Id") == upstream.org_id
                    return Platform.answer(self, {"member": actor})
                assert not any(k.lower().startswith(("x-aithru-", "x-space-")) for k in self.headers)
                if self.command == "POST":
                    assert self.path == "/shared/api/reports/r1/verify-code"
                    data = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                    if data["code"] == "ABCD":
                        return Platform.answer(self, {"accessProof":"proof:+/=="})
                    return Platform.answer(self, {"error":"invalid"}, status=403)
                if self.server.revoked:
                    return Platform.answer(self, {"error":"revoked"}, status=403)
                if self.path == "/shared/api/reports/r1" and self.headers.get("X-Drive-Access-Proof") != "proof:+/==":
                    return Platform.answer(self, {"error":"required"}, status=403)
                self.send_response(206 if self.headers.get("Range") == "bytes=0-3" else 200)
                self.send_header("Cache-Control", "public, max-age=3600")
                self.send_header("Set-Cookie", "fixture=bad; Path=/")
                self.send_header("X-Space-Generation", "untrusted")
                self.end_headers()
                self.wfile.write(b"data")

            def do_POST(self):
                if self.path.startswith("/shared/api/"):
                    return self.shared()
                assert self.path == "/api/open" and self.headers.get("X-Aithru-User-Id") == "u1"
                assert "X-Space-Generation" not in self.headers
                self.send_response(200)
                self.send_header("X-Space-Generation", "upstream-placeholder")
                self.end_headers()

            def do_GET(self):
                if self.path.startswith("/shared/api/"):
                    return self.shared()
                if self.path == "/api/v1/reports/report_1":
                    assert self.headers.get("X-Aithru-User-Id") == "u1" and self.headers.get("X-Aithru-Org-Id") == upstream.org_id
                    assert not self.headers.get("Cookie") and not self.headers.get("Authorization")
                if self.path == "/redirect":
                    self.send_response(302)
                    self.send_header("Location", "/file/id?sign=x%2By")
                    self.end_headers()
                    return
                self.send_response(200)
                if self.path.startswith("/assets/"):
                    self.send_header("Content-Type", "text/javascript; charset=utf-8")
                    self.send_header("Cache-Control", "public, max-age=31536000, immutable")
                    self.send_header("Vary", "Accept-Encoding")
                self.end_headers()
                self.wfile.write(self.path.encode())

            def log_message(self, *args):
                pass

        reports = ThreadingHTTPServer(("127.0.0.1", 0), Reports)
        reports.revoked = False
        threading.Thread(target=reports.serve_forever, daemon=True).start()
        stack.callback(reports.server_close)
        stack.callback(reports.shutdown)
        upstream.reports_url = f"http://127.0.0.1:{reports.server_port}"

        def visitor(client, host, workspace):
            def visit(path, code=None, want=200, **extra):
                headers = {"Content-Type":"application/json", "Origin":host, **extra}
                data = None if code is None else json.dumps({"code":code}).encode()
                request = Request(host + workspace + "/_apps/reports/shared/api/" + path, data, headers)
                try:
                    response = client.open(request, timeout=8)
                except HTTPError as error:
                    response = error
                with response:
                    body = response.read()
                    assert response.status == want, (path, response.status, body[:160])
                    assert not response.headers.get("Set-Cookie")
                    if host == origin:
                        assert response.headers.get_all("Cache-Control") == ["private, no-store"]
                        assert not response.headers.get("X-Space-Generation")
                    return body
            assert visit("public", **{"Authorization":"Bearer fake","X-Aithru-User-Id":"u1",
                "X-Space-Guest":"share","X-Space-Binding":"wrong","X-Aithru-Activity":"interactive"}) == b"data"
            resource = "reports/r1"
            assert json.loads(visit(resource, want=403))["error"] == "required"
            verify = resource + "/verify-code"
            visit(verify, "ABCD", 403, Origin="https://other.invalid")
            assert json.loads(visit(verify, "BAD1", 403))["error"] == "invalid"
            proof = json.loads(visit(verify, "ABCD"))["accessProof"]
            headers = {"X-Drive-Access-Proof":proof, "Range":"bytes=0-3"}
            assert visit(resource, want=206, **headers) == b"data"
            reports.revoked = True
            assert json.loads(visit(resource, want=403, **headers))["error"] == "revoked"
            reports.revoked = False
        runs = [
            ([], "devorg", None),
            (["-transport", "wss"], "devorg", None),
            (["-org", "new-east"], "new-east", new_org["id"]),
            (["-org", "east-lab", "-transport", "tcp", platform], "east-lab", "local-east"),
            (["-org", "east-lab", platform], "east-lab", "local-east"),
        ]
        binding_ids = set()
        credentials = set()
        for attempt, (args, org, local_org) in enumerate(runs):
            expected_transport = args[args.index("-transport") + 1] if "-transport" in args else "quic"
            upstream.org_id = local_org
            upstream.slug = org
            label = f"auto-gateway-{attempt}"
            web = f"http://127.0.0.1:{upstream.server_port}" if local_org else ""
            runner = first_runner if attempt == 0 else launch(runner_args + args, label, dict(runner_env, GATEWAY_PLATFORM_WEB_URL=web))
            def fresh_online():
                assert runner.poll() is None, (tmp / (label + ".log")).read_text()
                snapshot = state()
                for row in snapshot["organizations"]:
                    if row["code"] != org:
                        continue
                    for binding in row["bindings"]:
                        key = snapshot["online"].get(binding["id"])
                        if key and binding["state"] == "active" and key in binding["credentials"]:
                            assert snapshot["protocols"][binding["id"]] == expected_transport
                            assert "local_org" not in binding
                            assert "gateway" not in binding
                            return binding["id"], key
            binding_id, key = until(fresh_online, seconds=60)
            assert binding_id not in binding_ids and key not in credentials
            binding_ids.add(binding_id)
            credentials.add(key)
            if local_org:
                lan = f"http://127.0.0.1:{gateway_port}"
                # A fresh browser per customer deployment.
                local_client = browser()
                for path in ("/", "/space", "/space/"):
                    with local_client.open(lan + path) as page:
                        assert page.url == lan + "/space/login" and b'Aithru Space' in page.read()
                stale = Request(lan + "/", headers={"Cookie":"AITHRU_GATEWAY=" + "x"*43})
                with local_client.open(stale) as page:
                    assert page.url == lan + "/space/login"
                direct_login = Request(lan + "/space/api/auth/session/login",
                                       data=b'{"identifier":"00127","password":"fixture-password"}',
                                       headers={"Content-Type":"application/json", "Origin":lan})
                with local_client.open(direct_login) as response:
                    assert json.load(response)["currentOrg"] == {"id":local_org}
                    cookies = response.headers.get_all("Set-Cookie")
                    assert len(cookies) == 1 and cookies[0].startswith("AITHRU_GATEWAY=") and "Max-Age=" in cookies[0] and "HttpOnly" in cookies[0]
                with local_client.open(lan + "/") as page:
                    assert page.url == lan + "/space/apps" and b"/assets/portal.js" in page.read()
                restore = Request(lan + "/space/api/auth/session/restore", data=b"{}",
                                  headers={"Content-Type":"application/json", "Origin":lan})
                with local_client.open(restore) as response:
                    assert json.load(response)["currentOrg"] == {"id":local_org}
                with local_client.open(lan + "/api/health") as response:
                    assert json.load(response) == {"gateway":"running"}
                dev_member = browser()
                login_member(dev_member,org,204)
                profile = req(dev_member, "/api/auth/me")
                cloud_org = next(o for o in state()["organizations"] if o["code"] == org)
                assert profile["orgId"] == cloud_org["id"] and profile["name"] == cloud_org["name"]
                assert profile["org"] == org and profile["apps"] == [{"appName":"云盘"}]
                enter_portal(dev_member, org)
                workspace = "/o/" + org + "/space"
                assert req(dev_member, workspace + share) == {"workspace":org}
                portal_request(dev_member,workspace+"/internal/cloud/status",want=404)
                base = workspace+"/_apps/reports/"
                asset = base + "assets/Report-ABcd1234.js"
                with dev_member.open(origin + asset) as response:
                    assert response.headers.get_all("Cache-Control") == ["private, max-age=86400, immutable"]
                    vary = ",".join(response.headers.get_all("Vary")).lower()
                    assert "cookie" in vary and "accept-encoding" in vary
                with browser().open(origin + asset) as response:
                    assert response.headers.get_all("Cache-Control") == ["private, no-store"]
                assert req(browser(), workspace + "/api/portal/apps/reports/shared-entry?abi=1")["appKey"] == "reports"
                visitor(browser(), lan, "/space")
                visitor(browser(), origin, workspace)
                assert req(dev_member, base + "shared/api/member") == {"member":"u1"}
                for path in (base, base + "widgets.assets.json", base + "assets/report.js", asset + "?v=1"):
                    with dev_member.open(origin + path) as response:
                        assert response.headers.get_all("Cache-Control") == ["private, no-store"]
                with local_client.open(lan + "/space/sharing") as page:
                    sharing = page.read()
                    assert b"/assets/portal.js" in sharing
                    assert portal_request(dev_member, workspace+"/sharing") == sharing
                generation = req(dev_member, "/api/organizations")["generation"]
                opened = Request(origin + base + "api/open", data=b"{}",
                                 headers={"Origin":origin, "X-Space-Generation":generation})
                with dev_member.open(opened) as response:
                    assert response.headers.get_all("X-Space-Generation") == [generation]
                assert portal_request(dev_member,base+"api/v1/reports/report_1") == b"/api/v1/reports/report_1"
                portal_request(browser(),base+"api/v1/reports/report_1",want=401)
                for path, expected in (
                    ("/_apps/reports/redirect", b"/file/id?sign=x%2By"),
                    ("/_apps/reports/archive/2026?q=1", b"/archive/2026?q=1"),
                ):
                    with local_client.open(lan + "/space" + path) as response:
                        assert response.read() == expected
                    assert portal_request(dev_member, workspace + path) == expected
                assert portal_request(browser(), base) == b"/"
                portal_request(browser(), base+"widgets.assets.json", want=401)
                portal_request(browser(), base+"shared/api/reports/r1/verify-code", b"{}", want=403)
                no_cookies = browser()
                conversation = workspace+"/api/portal/apps/agent/proxy/v1/bot/conversation?tasks=omit&view=chat"
                portal_request(no_cookies, conversation, want=401, bearer="retired-hosted-token")
                portal_request(no_cookies, workspace+"/apps/private-resource", want=401, bearer="retired-hosted-token")
                portal_request(dev_member,workspace+"/api/auth/session/logout",b"{}",origin,204)
                portal_request(no_cookies,conversation,want=401,bearer="retired-hosted-token")
                portal_request(dev_member,workspace+"/api/me",want=401)
            runner.send_signal(signal.SIGINT)
            assert runner.wait(timeout=15) == 0
            run_log = (tmp / (label + ".log")).read_text()
            assert "local_org=" not in run_log
            for event in ( "Cloud issued a one-time registration code", "Device identity ready",
                          "online transport=" + expected_transport, "Received Ctrl-C (SIGINT)", "Cloud tunnel closed",
                          "Removed temporary development identity files", "LAN listener closed", "Gateway exited"):
                assert event in run_log, event
            if local_org:
                assert "Platform ready" in run_log and "Upstream response service=platform method=GET status=200" in run_log
                assert "fixture-password" not in run_log and "fixture-refresh" not in run_log
            assert not list(identity_tmp.glob("space-gateway-dev-*"))
            until(lambda: key not in state()["online"].values())
        print("PASS devorg re-enrollment with fresh identities and member login with configured Platform organizations")

        def active(org):
            row=next((o for o in state()["organizations"] if o["code"]==org),None)
            return next((b for b in row["bindings"] if b["state"]=="active"),{}) if row else {}
        def random_credential(code):
            secret=os.urandom(32)
            return {"Code":code,"CredentialID":str(uuid.uuid4()),"SecretDigest":hashlib.sha256(secret).hexdigest()}
        # A single code cannot activate the wrong org, or be consumed twice.
        req(member,"/api/admin/organizations",{"Org":"north"},want=401)
        req(admin,"/api/admin/grants",{"Org":"north","Purpose":"activate"},want=403)
        create_org("north","公网北区")
        north = next(o for o in state()["organizations"] if o["code"] == "north")
        assert north["name"] == "公网北区" and not north["bindings"]
        req(admin,"/api/admin/organizations",{"Org":"north","Name":"duplicate"},want=409)
        code=grant("north")
        preview = req(member, "/api/gateway/registration/preview", {"Code":code})
        assert preview["Org"]=="north" and "LocalOrg" not in preview
        assert req(member,"/api/gateway/registration/preview",{"Code":code}) == preview
        payload=random_credential(code)
        req(member,"/api/gateway/register",dict(payload, Org="east"),400)
        req(member,"/api/gateway/register",dict(payload, Gateway="fake"),400)
        north_binding=next(o for o in state()["organizations"] if o["code"]=="north")["bindings"][0]["id"]
        def compete(_):
            try:
                candidate=random_credential(code)
                registered=req(browser(),"/api/gateway/register",candidate)
                assert registered == {"Org":"north","Binding":north_binding,"CredentialID":candidate["CredentialID"]}
                return True
            except AssertionError as ex:
                assert ex.args[0][2]==403
                return False
        with concurrent.futures.ThreadPoolExecutor(2) as pool:
            assert sorted(pool.map(compete,range(2)))==[False,True]
        create_org("expired")
        expired=grant("expired")
        db_value("UPDATE registration_grant SET expires_at=now()-interval '1 second' WHERE binding_id=(SELECT id FROM gateway_binding WHERE org_id=(SELECT id FROM organization WHERE org_code='expired'))")
        req(member,"/api/gateway/register",random_credential(expired),403)
        create_org("cancelled")
        code_to_cancel=grant("cancelled")
        cancelled=next(o for o in state()["organizations"] if o["code"]=="cancelled")
        req(admin,"/api/admin/change",{"Org":"cancelled","Action":"revoke-grant","ID":cancelled["bindings"][0]["grants"][0]},204)
        req(member,"/api/gateway/register",random_credential(code_to_cancel),403)
        req(member,"/api/gateway/registration/preview",{"Code":expired},403)
        req(member,"/api/gateway/registration/preview",{"Code":code_to_cancel},403)
        assert db_value("select count(*) from information_schema.columns where table_name='gateway_binding' and column_name='local_org_id'")=="0"
        print("PASS grant expiry and cancellation")
        print("PASS operator-only grants, organization binding and concurrent one-time redemption")

        upstream.slug="east"
        west_api=ThreadingHTTPServer(("127.0.0.1",0),Platform)
        west_api.slug,west_api.org_id,west_api.reports_url="west","local-west",upstream.reports_url
        threading.Thread(target=west_api.serve_forever,daemon=True).start()
        stack.callback(west_api.server_close);stack.callback(west_api.shutdown)
        binary=tmp/"gateway"
        subprocess.run(["go","build","-o",binary,"."],cwd=ROOT/"gateway",check=True)
        def gateway(exit_id,code=None,org="east",transport=None):
            identity=tmp/(exit_id+".json")
            args=[binary,"-cloud-url",origin,"-identity-file",identity,
                  "-ca",tmp/"trust.crt"]
            if transport:
                args.extend(["-transport",transport])
            if code:
                cf=tmp/(exit_id+".code");cf.write_text(code);cf.chmod(0o600)
                args.extend(["-registration-code-file",cf])
            service=west_api if org=="west" else upstream
            args.append(f"platform=http://127.0.0.1:{service.server_port}")
            if exit_id=="east-new":
                with socket.socket() as listener:
                    listener.bind(("127.0.0.1",0))
                    addr="127.0.0.1:"+str(listener.getsockname()[1])
                proc=launch(args[:-1]+["-listen","127.0.0.1:0","-ip-site","platform",args[-1]],exit_id,dict(env,GATEWAY_MANAGEMENT_HOST=addr))
                pairing="http://"+addr+"/internal/cloud/pairing"
                headers={"X-Space-Local-Org-Id":"local-east","Content-Type":"application/json"}
                internal=build_opener(ProxyHandler({}))
                def waiting():
                    assert proc.poll() is None,(tmp/(exit_id+".log")).read_text()
                    try:
                        return json.load(internal.open(Request(pairing,headers=headers)))
                    except URLError:
                        return None
                review=until(waiting)
                assert review["replacement"] and active("east")["id"]==bind
                response=internal.open(Request(pairing+"/confirm",json.dumps({"challenge":review["challenge"]}).encode(),headers=headers))
                assert json.load(response)["decision"]=="confirm"
            else:
                proc=launch(args,exit_id,env)
            def ready():
                assert proc.poll() is None, (tmp/(exit_id+".log")).read_text()
                if not identity.exists(): return False
                key=json.loads(identity.read_text())
                if code and key["GrantDigest"] != hashlib.sha256(base64.urlsafe_b64decode(code+'=')).hexdigest():
                    return False
                snapshot=state()
                if key["ID"] not in snapshot["online"].values(): return False
                assert snapshot["protocols"][key["Binding"]] == (transport or "quic")
                return key
            key=until(ready)
            if exit_id=="east-new":
                def diagnostics():
                    with internal.open("http://"+addr+"/internal/cloud/status",timeout=3) as response:
                        status=json.load(response)
                    return status if status["online"] else None
                status=until(diagnostics)
                assert status["configuredTransports"]==["quic","tcp","wss"]
                assert status["currentTransport"]=="quic"
            assert identity.stat().st_mode & 0o077 == 0
            assert key["Org"]==org and key["Binding"]==active(org)["id"]
            assert "Gateway" not in key and (not code or not cf.exists())
            return proc,key
        create_org("east")
        first=grant("east")
        proc,key=gateway("east-original",first)
        bind=active("east")["id"]
        stop(proc)
        # Restore the durable pre-response state. Retrying the consumed grant must
        # authenticate the saved candidate, not register a second credential.
        identity=tmp/"east-original.json"
        identity.write_text(json.dumps(key))
        identity.rename(tmp/"east-original.json.pending")
        proc,recovered=gateway("east-original",first,transport="tcp")
        assert recovered["ID"]==key["ID"] and len(active("east")["credentials"])==1
        stop(proc);proc,key2=gateway("east-original")
        assert key2["ID"]==key["ID"] and active("east")["id"]==bind
        upstream.org_id="org_other_same_slug"
        until(lambda: key["ID"] not in state()["online"].values(),seconds=18)
        assert proc.poll() is None
        portal_request(browser(), "/o/east/space" + share, want=503)
        upstream.org_id="local-east"
        until(lambda: key["ID"] in state()["online"].values(),seconds=25)
        assert active("east")["id"]==bind
        print("PASS changed Platform ID suspends public tunnel until original mapping returns")
        login_member(member,"east",204)
        enter_portal(member, "east")
        assert db_value("select count(*) from information_schema.columns where table_name='remote_session' and column_name='refresh_box'") == "0"
        live_expiry = "select extract(epoch from expires_at)::bigint from remote_session where revoked_at is null order by expires_at desc limit 1"
        initial_expiry = int(db_value(live_expiry))
        with member.open(Request(origin + "/o/east/space/api/me", headers={"Origin":origin,"X-Aithru-Activity":"interactive"})) as renewal:
            assert renewal.status == 200
            cookies = renewal.headers.get_all("Set-Cookie")
            assert len(cookies) == 2 and all(ck.startswith("__Host-space-") for ck in cookies)
        assert int(db_value(live_expiry)) == initial_expiry + 86400
        me=req(member,"/api/auth/me")
        assert me["org"]=="east" and me["apps"]==[{"appName":"云盘"}]
        req(member,"/api/admin/state",want=401)
        create_org("west")
        _,west=gateway("west-gw",grant("west"),org="west",transport="wss")
        assert west["ID"] in state()["online"].values() and key["ID"] in state()["online"].values()
        # An east session can only use the visitor flow on a west link.
        before = req(member, "/api/organizations")["generation"]
        assert req(member, "/o/west/space" + share) == {"workspace":"west"}
        visitor(member, origin, "/o/west/space")
        probe = Request(origin+"/o/west/space/api/auth/session/restore", b"{}", {"Origin":origin, "X-Space-Share":"1"})
        try:
            member.open(probe)
            raise AssertionError("unexpected guest session")
        except HTTPError as error:
            assert error.code == 401 and not error.headers.get("Set-Cookie")
        with member.open(origin + "/o/west/space/login?next=/o/west/space" + share) as page:
            html = page.read()
            assert b'data-target-org="west"' in html and b'data-next="/apps/agent/shared/threads/t1"' in html
        for path in ("/api/me", "/_apps/reports/api/open", "/api/portal/apps"):
            portal_request(member, "/o/west/space" + path, want=409)
        for action in ("restore", "logout"):
            portal_request(member, "/o/west/space/api/auth/session/" + action, b"{}", origin, 409)
        assert req(member, "/api/organizations")["current"] == "east"
        assert req(member, "/api/organizations")["generation"] == before
        print("PASS LAN and public guest, code, proof, revocation, scoped member and cross-org isolation")
        outsider=browser()
        login_member(outsider,"west",403)
        req(outsider,"/api/auth/me",want=401)
        sessions_url = "/api/admin/sessions?org=east"
        events_url = "/api/admin/events?org=east"
        req(member, sessions_url, want=401)
        req(member, events_url, want=401)
        rename = {"Action": "rename", "Org": "east", "Name": "东区运营"}
        req(member, "/api/admin/change", rename, 401)
        req(admin, "/api/admin/change", {**rename, "Name": "   "}, 409)
        req(admin, "/api/admin/change", rename, 204)
        renamed = req(member, "/api/auth/me")
        assert renamed["orgId"] == me["orgId"] and renamed["name"] == "东区运营"
        (original,) = req(admin, sessions_url)
        assert set(original) == {"id","grant_id","temporary","expires_at","added_at"}
        assert original["temporary"] is False
        other = browser()
        req(other, "/api/auth/start", {"OrgName": " 东区运营 "}, 400)
        create_org("east-namesake", "东区运营")
        req(browser(), "/api/auth/start", {"OrgName": "东区运营"}, 400)
        req(browser(), "/api/auth/start", {"Org": "east"}, 403)
        login_member(other,"east")
        enter_portal(other, "east")
        sid = next(row["id"] for row in req(admin, sessions_url) if row["id"] != original["id"])
        revoke = {"Org":"east", "Action":"revoke-session", "ID":sid}
        req(admin, "/api/admin/change", {**revoke, "Org":"west"}, 403)
        upstream.socket_closed = threading.Event()
        # Real TLS upgrade through Cloud and the authenticated Gateway. The
        # generation travels as a query parameter and must not reach Platform.
        path = "/o/east/space/api/portal/socket?__space_generation="+sid
        request = Request(origin+path)
        jar = next(h.cookiejar for h in other.handlers if hasattr(h,"cookiejar"))
        jar.add_cookie_header(request)
        conn = stack.enter_context(context.wrap_socket(socket.create_connection(("127.0.0.1",port),timeout=6),server_hostname="localhost"))
        ws_key = base64.b64encode(os.urandom(16)).decode()
        conn.sendall((f"GET {path} HTTP/1.1\r\nHost: localhost:{port}\r\nOrigin: {origin}\r\n"
                      "Connection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\n"
                      f"Sec-WebSocket-Key: {ws_key}\r\nCookie: {request.get_header('Cookie')}\r\n\r\n").encode())
        ws = stack.enter_context(conn.makefile("rb"))
        status = ws.readline()
        assert b" 101 " in status, status
        while ws.readline() not in (b"\r\n",b""): pass
        assert ws.read(4)==b"\x81\x02ok"
        upstream.disconnected = threading.Event()
        with other.open(origin + "/o/east/space/api/portal/stream",timeout=6) as stream:
            assert stream.readline() == b"data: running\n"
            start = time.monotonic()
            req(admin, "/api/admin/change", revoke, 204)
            assert upstream.disconnected.wait(5), "revoked upstream still active"
            assert upstream.socket_closed.wait(max(0,5-(time.monotonic()-start))), "revoked WebSocket still active"
            assert not ws.read(1)
            # A revoked peer may keep its end of the TCP socket open. It must
            # not pin the old tunnel while Cloud waits for a second EOF.
            until(lambda: all(not x["active"] for x in req(admin, "/api/admin/state?org=east")["traffic"].values()), seconds=4)
            elapsed=time.monotonic()-start
            assert elapsed<5,elapsed
        with member.open(Request(origin+"/o/east/space/api/portal/transfer", headers={"Range":"bytes=2-5","If-Range":'"v1"'}),timeout=5) as download:
            assert download.status==206 and download.headers["Content-Range"]=="bytes 2-5/6"
            assert download.headers["ETag"]=='"v1"' and download.read()==b"cdef"
        print(f"PASS revoked SSE and WebSocket released in {elapsed:.2f}s, other session retained range and ETag")
        assert req(admin, sessions_url) == [original]
        req(other, "/api/auth/me", want=401)
        portal_request(other, "/o/east/space/api/me", want=401)
        events = req(admin, events_url)["events"]
        assert all(e["org"] == "east" for e in events)
        event = next(e for e in events if e["action"] == "revoke-session")
        assert event["actor"] == "admin" and event["target"] == sid
        older = req(admin, events_url + "&before=" + event["id"])["events"]
        assert older == events[events.index(event) + 1:]
        db_value("INSERT INTO audit_event(actor_kind,actor_id,action,org_id) SELECT 'admin','fixture','rename',id FROM organization CROSS JOIN generate_series(1,51) WHERE org_code='north'")
        first_page = req(admin, "/api/admin/events?org=north")
        assert len(first_page["events"]) == 50 and first_page["more"]
        next_page = req(admin, "/api/admin/events?org=north&before=" + first_page["events"][-1]["id"])
        assert next_page["events"] and not next_page["more"]
        assert not {e["id"] for e in first_page["events"]}.intersection(e["id"] for e in next_page["events"])
        assert "summary" not in next_page
        # The credentials are behind 51 newer renames. Filter before limiting the page.
        credentials = req(admin, "/api/admin/events?org=north&category=credential&hours=24")
        assert {e["action"] for e in credentials["events"]} == {"grant.activate", "enroll.activate"}
        assert credentials["summary"] == first_page["summary"]
        assert credentials["summary"]["total"] == 50 + len(next_page["events"])
        assert credentials["summary"]["credentials"] == 2 and credentials["summary"]["management"] == 52
        scope = "/api/admin/metrics?org=east"
        req(member, scope, want=401)
        req(admin, "/admin/orgs/unknown-org", want=404)
        req(admin, "/api/admin/state?org=unknown-org", want=404)
        detail = req(admin, "/api/admin/state?org=east")
        assert [o["code"] for o in detail["organizations"]] == ["east"]
        assert set(detail["online"]) == {bind}
        metrics = req(admin, scope)
        assert metrics["sessions"] == 1 and metrics["registrations"] == 1
        assert metrics["connects"] >= 3 and metrics["disconnects"] >= 2
        assert set(metrics["bindings"]) == {bind}
        assert metrics["bindings"][bind]["connects"] == metrics["connects"]
        assert len(metrics["days"]) == 7 and sum(d["connects"] for d in metrics["days"]) == metrics["connects"]
        db_value("INSERT INTO audit_event(occurred_at,actor_kind,actor_id,action,org_id,binding_id) SELECT now()-interval '3 days','gateway','fixture','gateway.disconnected',org_id,id FROM gateway_binding WHERE org_id=(SELECT id FROM organization WHERE org_code='east') AND state='active'")
        historical = req(admin, scope)
        assert historical["disconnects"] == metrics["disconnects"]
        assert sum(d["disconnects"] for d in historical["days"]) == 1 + sum(d["disconnects"] for d in metrics["days"])
        connections = events_url + "&binding=" + bind + "&category=connection&hours="
        day, week = req(admin, connections + "24"), req(admin, connections + "168")
        assert day["summary"] == week["summary"]
        assert day["summary"]["disconnects"] == metrics["disconnects"]
        assert len(week["events"]) == 1 + len(day["events"])
        assert all(e["action"] in {"gateway.online", "gateway.disconnected"} for e in week["events"])
        assert req(admin, "/api/admin/metrics")["connects"] > metrics["connects"]
        assert not req(admin, "/api/admin/events?org=west&binding=" + bind)["events"]
        print("PASS scoped organization details, connection counters and seven-day history")
        print("PASS admin rename, isolated session revocation and filtered audit pagination")
        print("PASS simultaneous org tunnels and local member isolation")
        print("PASS persisted gateway identity, shared-port TCP, default QUIC and pinned WSS")

        # Cloud reloads a renewed server leaf. Both clients still trust only the original CA.
        renew_leaf()
        assert req(member,"/api/auth/me")["org"]=="east"
        stop(proc);proc,after_renewal=gateway("east-original")
        assert after_renewal["ID"]==key["ID"]
        print("PASS renewed TLS leaf, existing session and reconnect with original Gateway identity")
        # A live rotation cannot be cancelled as if its result were known. Only
        # after revocation may the authenticated device discard that candidate.
        def rotation_check():
            raw = base64.urlsafe_b64decode(cancel_code+"=")
            return {"ID":key["ID"],"Secret":key["Secret"],"Binding":bind,
                    "CandidateID":candidate_id,"CandidateSecret":candidate_secret,
                    "GrantDigest":hashlib.sha256(raw).hexdigest(),"Cancel":True}
        candidate_id=str(uuid.uuid4())
        candidate_secret=base64.urlsafe_b64encode(os.urandom(32)).decode().rstrip("=")
        cancel_code=grant("east",purpose="rotate",replaces=bind)
        req(browser(),"/api/gateway/rotation",rotation_check(),403)
        req(admin,"/api/admin/change",{"Org":"east","Action":"revoke-grant","ID":active("east")["grants"][0]},204)
        req(browser(),"/api/gateway/rotation",dict(rotation_check(),Secret=west["Secret"]),403)
        assert req(browser(),"/api/gateway/rotation",rotation_check())["state"]=="cancelled"
        assert state()["online"][bind]==key["ID"]
        print("PASS live rotation protected; cancellation requires revoked grant and valid predecessor")
        rotation=grant("east",purpose="rotate",replaces=bind);stop(proc)
        req(browser(),"/api/gateway/register",random_credential(rotation),403)
        for proof in (west,dict(key,Secret=west["Secret"])):
            payload=dict(random_credential(rotation),Current={k:proof[k] for k in ("ID","Secret","Binding")})
            req(browser(),"/api/gateway/register",payload,403)
        assert active("east")["last_rejected"]
        proc,new=gateway("east-original",rotation)
        assert not active("east")["last_rejected"]
        req(browser(),"/api/gateway/verify",{"ID":key["ID"],"Secret":key["Secret"]},403)
        assert active("east")["id"]==bind
        req(admin,"/api/admin/grants",{"Org":"east","Purpose":"activate"},409)
        req(admin,"/api/admin/grants",{"Org":"east","LocalOrg":"changed","Purpose":"activate","ReplacesID":bind},400)
        superseded=grant("east",replaces=bind)
        replacement=grant("east",replaces=bind);assert active("east")["id"]==bind
        req(browser(),"/api/gateway/register",random_credential(superseded),403)
        req(browser(),"/api/gateway/register",dict(random_credential(replacement),
            Current={k:new[k] for k in ("ID","Secret","Binding")}),403)
        assert state()["online"][bind]==new["ID"]
        next_proc,newer=gateway("east-new",replacement)
        assert active("east")["id"]!=bind
        assert bind not in state()["online"] and state()["online"][west["Binding"]]==west["ID"]
        assert db_value(f"SELECT count(*) FROM gateway_credential WHERE binding_id='{bind}' AND revoked_at IS NULL")=="0"
        assert db_value(f"SELECT count(*) FROM browser_grant WHERE binding_id='{bind}' AND revoked_at IS NULL")=="0"
        history = req(admin, "/api/admin/state?org=east")["organizations"][0]["bindings"]
        assert any(b["id"] == bind and b["state"] == "retired" and b["retired_at"] for b in history)
        assert req(admin, "/api/admin/events?org=east&binding=" + bind)["events"]
        assert req(admin, "/api/admin/metrics?org=east")["registrations"] == 2
        req(member,"/api/auth/me",want=401)
        portal_request(member,"/o/east/space/api/me",want=401)
        req(browser(),"/api/gateway/verify",{"ID":new["ID"],"Secret":new["Secret"]},403)
        # A retired member cookie must not block a login under the replacement.
        assert db_value(f"SELECT count(*) FROM remote_session WHERE binding_id='{bind}' AND revoked_at IS NULL")=="0"
        login_member(member,"east")
        # Generic permission failures preserve login. Definitive membership failures clear it.
        upstream.restore_failure="AITHRU_PERMISSION_DENIED"
        portal_request(member,"/o/east/space/api/auth/session/restore",b"{}",origin,403)
        assert req(member,"/api/organizations")["current"]=="east"
        upstream.restore_failure="AITHRU_AUTH_USER_DISABLED"
        portal_request(member,"/o/east/space/api/auth/session/restore",b"{}",origin,401)
        assert not req(member,"/api/organizations")["current"]
        upstream.restore_failure=None
        temporary = browser()
        login_member(temporary,"east",temporary=True)
        assert any(s["temporary"] for s in req(admin, sessions_url))
        req(admin,"/api/admin/change",{"Org":"east","Action":"revoke-credential","ID":newer["ID"]},204)
        until(lambda:newer["ID"] not in state()["online"].values())
        until(lambda:"Cloud tunnel stopped" in (tmp/"east-new.log").read_text())
        assert next_proc.poll() is None  # LAN remains available after Cloud revocation
        logout = json.loads(portal_request(temporary,"/o/east/space/api/auth/session/logout",b"{}",origin))
        assert logout["localConfirmed"] is False
        ended=req(temporary,"/api/organizations")
        assert not ended["current"] and not ended["organizations"]
        req(temporary,"/api/organizations/remove",{"org":"east"},204)
        print("PASS offline logout clears temporary authorization and session")
        assert any(e["action"]=="revoke-credential" for e in state()["events"])
        assert active("north")["id"]==north_binding
        req(admin,"/api/admin/change",{"Org":"east","Action":"disable"},204)
        req(member,"/api/auth/start",{"Org":"east"},403)
        req(admin,"/api/admin/change",{"Org":"east","Action":"enable"},204)
        req(member,"/api/auth/me",want=401)
        print("PASS rotation, atomic replacement, stale user session rejection, live tunnel revocation and audit")
        # Wait for the known device to receive PAUSED before re-enabling.
        req(admin,"/api/admin/change",{"Org":"west","Action":"disable"},204)
        until(lambda: "Organization paused" in (tmp/"west-gw.log").read_text())
        assert west["Binding"] not in state()["online"]
        portal_request(browser(), "/o/west/space" + share, want=404)
        req(admin,"/api/admin/change",{"Org":"west","Action":"enable"},204)
        until(lambda:state()["online"].get(west["Binding"])==west["ID"],seconds=50)
        print("PASS paused device automatically reconnects with the original binding and credential")

        dev.send_signal(signal.SIGINT)
        assert dev.wait(timeout=15) == 0
        assert not (tmp/"postgres/postmaster.pid").exists()
        output = (tmp/"dev.log").read_text()
        assert "Received Ctrl-C" in output and "PostgreSQL stopped" in output and "Cloud stopped" in output
        assert "[HTTP] POST /api/admin/login → 204" in output
        assert "fixture-password" not in output and key["Secret"] not in output
        print("PASS dev request logs and Ctrl-C shutdown")



if __name__ == "__main__":
    # A background shell job may inherit SIG_IGN. The child shell then
    # cannot install its Ctrl-C trap, even when signalled explicitly.
    if signal.getsignal(signal.SIGINT) == signal.SIG_IGN:
        signal.signal(signal.SIGINT, signal.default_int_handler)
    suite()
