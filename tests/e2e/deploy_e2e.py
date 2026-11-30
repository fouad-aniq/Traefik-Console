#!/usr/bin/env python3
"""End-to-end test of the deploy/ Compose files, run the way the README tells a user to.

For each bundle it copies the folder (or unpacks a published release bundle), makes only
the edits the README asks for, runs the README's first-time commands and `docker compose
up`, then uses Console like a person would: setup token from the logs, administrator,
pages' API calls, Console's own route through Traefik, then one of every object:

  service + route      traffic reaches the service through Traefik
  entrypoint           static change; Traefik is restarted (by Console where it has Docker
                       access, by `docker compose restart traefik` where the README says so)
                       and listens on it
  resolver             Let's Encrypt staging, http-01; Traefik restarts with it
  certificate + domain an uploaded certificate, a domain using it, a route on that domain:
                       Traefik serves exactly that certificate over HTTPS
  middlewares + chain  headers + rateLimit in a chain on the route: the header comes back
  snapshot             back up, delete the route, restore: it serves again
  delete               every object is removed again and Traefik keeps running

With CrowdSec: keys created by Console, the bouncer plugin installed with a Traefik
restart, and a ban that really blocks traffic. Last, Console restarts and keeps it all.

  # Test the image built from this checkout (CI, before a release):
  python3 tests/e2e/deploy_e2e.py --image traefik-console:e2e
  # Test what users download today (published bundle, pinned image, nothing replaced):
  python3 tests/e2e/deploy_e2e.py --release latest
  # On a workstation where ports 80/443/8081 or the names traefik/crowdsec are taken:
  python3 tests/e2e/deploy_e2e.py --image traefik-console:e2e --local

Everything it starts is removed at the end (use --keep to leave a failed stack running).
"""
import argparse
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import socket
import ssl
import subprocess
import sys
import tarfile
import tempfile
import time
import traceback
import urllib.error
import urllib.request
from http.cookiejar import CookieJar

ROOT = Path(__file__).resolve().parents[2]
REPO = "fouad-aniq/Traefik-Console"
LATEST = "ghcr.io/fouad-aniq/traefik-console:latest"
TOKEN = re.compile(r"TCS(?:-[A-Z2-7]{4}){4}")
HOST = "console.example.com"   # the example CONSOLE_HOST in every bundle
BUNDLES = ["traefik-console", "traefik-console-crowdsec", "console-only"]


class Failure(AssertionError):
    pass


def step(msg):
    print(f"  · {msg}", flush=True)


def run(*args, cwd=None, data=None, check=True, timeout=600):
    r = subprocess.run(args, cwd=cwd, input=data, text=True, capture_output=True, timeout=timeout)
    if check and r.returncode:
        # Never print output that may hold credentials (setup tokens are single-use and harmless).
        raise Failure(f"`{' '.join(map(str, args[:4]))} …` failed (exit {r.returncode}): {r.stderr.strip()[-600:]}")
    return r.stdout


def wait_for(what, probe, seconds=120, every=2):
    end = time.time() + seconds
    last = None
    while time.time() < end:
        try:
            result = probe()
            if result:
                return result
        except Exception as err:  # noqa: BLE001 — retried until the deadline
            last = err
        time.sleep(every)
    raise Failure(f"timed out waiting for {what}" + (f": {last}" if last else ""))


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


# ---------------------------------------------------------------- getting the files

def fetch_release(tag, into):
    """Download and unpack the release bundle exactly as the release notes say."""
    api = f"https://api.github.com/repos/{REPO}/releases/" + ("latest" if tag == "latest" else f"tags/{tag}")
    if tag == "latest":
        # /latest skips pre-releases; take the newest release of any kind.
        api = f"https://api.github.com/repos/{REPO}/releases?per_page=1"
    req = urllib.request.Request(api, headers={"Accept": "application/vnd.github+json", "User-Agent": "deploy-e2e"})
    if os.environ.get("GITHUB_TOKEN"):
        req.add_header("Authorization", "Bearer " + os.environ["GITHUB_TOKEN"])
    with urllib.request.urlopen(req, timeout=30) as r:
        rel = json.load(r)
    rel = rel[0] if isinstance(rel, list) else rel
    url = next(a["browser_download_url"] for a in rel["assets"] if a["name"] == "traefik-console-deploy.tar.gz")
    archive = into / "bundle.tar.gz"
    with urllib.request.urlopen(url, timeout=120) as r, open(archive, "wb") as f:
        shutil.copyfileobj(r, f)
    with tarfile.open(archive) as t:
        t.extractall(into, filter="data")
    print(f"Release {rel['tag_name']}: {url}", flush=True)
    return into / "traefik-console-deploy"


# ---------------------------------------------------------------- one stack

class Stack:
    def __init__(self, source, folder, args):
        self.folder = folder
        self.args = args
        self.project = f"e2e-{folder}-{secrets.token_hex(3)}"
        self.dir = Path(tempfile.mkdtemp(prefix=self.project + "-")) / folder
        shutil.copytree(source / folder, self.dir)   # "copy it to your server"
        self.file = self.dir / "docker-compose.yml"
        self.ports = {}
        self.names = {"traefik": "traefik", "crowdsec": "crowdsec"}
        self.traefik_owner = self   # console-only: the stack that runs the user's Traefik

    # The README's edits, and nothing else.
    def edit(self, extra=()):
        text = self.file.read_text()
        edits = []
        if self.args.image:
            assert LATEST in text, "the Console image line is missing"
            edits.append((LATEST, self.args.image))
        uid, gid = os.getuid(), os.getgid()
        if (uid, gid) != (1000, 1000):   # "If `id -u` prints another number, change it."
            edits.append(('"1000:1000"', f'"{uid}:{gid}"'))
        sock = Path("/var/run/docker.sock")
        if self.folder == "console-only" and sock.exists():   # "group_add: stat -c %g /var/run/docker.sock"
            edits.append(('group_add: ["999"]', f'group_add: ["{sock.stat().st_gid}"]'))
        # Ports: the README's private variant ("127.0.0.1:80:8000"), or free ones with --local.
        for public, inner in (("80", "8000"), ("443", "8443")):
            port = free_port() if self.args.local else int(public)
            self.ports[public] = port
            edits.append((f'"{public}:{inner}"', f'"127.0.0.1:{port}:{inner}"'))
        console = free_port() if self.args.local else 8081
        self.ports["8081"] = console
        edits.append(('"127.0.0.1:8081:8081"', f'"127.0.0.1:{console}:8081"'))
        if self.args.local:   # names that may already exist on a workstation
            for svc in ("traefik", "crowdsec"):
                self.names[svc] = f"{self.project}-{svc}"
                edits += [(f"container_name: {svc} ", f"container_name: {self.names[svc]} "),
                          (f"{svc.upper()}_CONTAINER: {svc} ", f"{svc.upper()}_CONTAINER: {self.names[svc]} ")]
        for old, new in [*extra, *edits]:   # the caller's values first: the generic renames must not pre-empt them
            if old in text:
                text = text.replace(old, new)
        self.file.write_text(text)

    def first_time(self):
        """The README's first-time commands, run as the user (no sudo)."""
        if self.folder == "console-only":
            run("mkdir", "-p", "data/console", cwd=self.dir)
            return
        run("mkdir", "-p", "config/traefik/acme", "data/logs", "data/plugins", "data/console", cwd=self.dir)
        if self.folder == "traefik-console-crowdsec":
            run("touch", "data/logs/access.log", cwd=self.dir)

    def compose(self, *args, **kw):
        return run("docker", "compose", "-p", self.project, *args, cwd=self.dir, **kw)

    def up(self, *services):
        self.compose("up", "-d", "--wait", "--wait-timeout", "240", *services)

    @property
    def can_restart(self):
        return bool(re.search(r'^\s+ALLOW_TRAEFIK_RESTART: "true"', self.file.read_text(), re.M))

    def traefik_exec(self, *cmd):
        return run("docker", "exec", self.traefik_container(), *cmd)

    def traefik_container(self):
        return self.traefik_owner.compose("ps", "-q", "traefik").strip()

    def restart_traefik(self):
        self.traefik_owner.compose("restart", "traefik")

    def logs(self, service="console"):
        return self.compose("logs", "--no-color", service, check=False)

    def down(self):
        self.compose("down", "-v", "--remove-orphans", check=False, timeout=180)
        # Containers wrote as our user, but clean up as root in case a volume path is root-owned.
        image = self.args.image or "alpine:3.20"
        run("docker", "run", "--rm", "--network", "none", "--user", "0:0", "--entrypoint", "sh",
            "-v", f"{self.dir.parent}:/w", image, "-c", "rm -rf /w/*", check=False)
        shutil.rmtree(self.dir.parent, ignore_errors=True)


# ---------------------------------------------------------------- talking to Console

class Console:
    def __init__(self, url):
        self.url = url
        self.http = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(CookieJar()))
        self.csrf = ""

    def api(self, path, body=None, method=None, expect=(200,), headers=None, timeout=120):
        h = {"Content-Type": "application/json", "Idempotency-Key": secrets.token_hex(16), **(headers or {})}
        if self.csrf:
            h["X-CSRF-Token"] = self.csrf
        data = None if body is None else json.dumps(body).encode()
        req = urllib.request.Request(self.url + "/api/v1/" + path, data, h, method=method or ("GET" if body is None else "POST"))
        try:
            resp = self.http.open(req, timeout=timeout)
        except urllib.error.HTTPError as err:
            resp = err
        with resp:
            raw = resp.read()
        if resp.status not in expect:
            detail = raw[:400].decode(errors="replace")
            raise Failure(f"{req.method} /api/v1/{path} → {resp.status}: {detail}")
        return json.loads(raw) if raw.strip() else {}

    def put(self, path, body, version=None):
        cond = {"If-None-Match": "*"} if not version else {"If-Match": f'"{version}"'}
        return self.api(path, body, "PUT", (200, 201, 202), cond)

    def login(self, user, password):
        self.csrf = self.api("auth/login", {"username": user, "password": password})["csrf"]


def curl(url, host, *extra):
    """Status code of a request through Traefik, as a browser at `host` would send it."""
    out = run("curl", "-sk", "-o", "/dev/null", "-w", "%{http_code}", "--max-time", "10",
              "-H", f"Host: {host}", *extra, url, check=False)
    return int(out or 0)


# ---------------------------------------------------------------- the checks

def check_console(stack, c, password, traefik_url, https_url):
    step("health and setup token")
    wait_for("Console health", lambda: c.api("health").get("status") == "ok")
    c.api("routers", expect=(401,))
    if not TOKEN.search(stack.logs()):
        raise Failure("no setup token (TCS-…) in `docker compose logs console`")
    # The release notes' command must also print one while no administrator exists; it replaces the first.
    printed = TOKEN.findall(stack.compose("exec", "-T", "console", "server", "admin", "setup-token"))
    if not printed:
        raise Failure("`docker compose exec console server admin setup-token` printed no token")
    step("create the administrator with the setup token")
    r = c.api("auth/setup", {"setup_token": printed[-1], "username": "admin", "password": password}, expect=(200, 201))
    c.csrf = r["csrf"]
    tokens = printed
    c.api("auth/setup", {"setup_token": tokens[-1], "username": "x", "password": password}, expect=(401, 403, 409, 410, 422))

    step("every page loads its data")
    for path in ("config/state", "routers", "services", "middlewares", "chains", "entrypoints",
                 "resolvers", "certificates", "domains", "plugins", "snapshots", "operations?limit=5"):
        c.api(path)

    routers = c.api("routers")
    names = [r["name"] for r in routers]
    if stack.folder != "console-only":
        step(f"Console's own route answers through Traefik at https://{HOST}")
        managed = [r for r in routers if r.get("origin") == "managed"]
        if not any(r["name"] == "console" for r in managed):
            raise Failure(f"no managed `console` route after first start (routers: {names})")
        wait_for("Console through Traefik", lambda: curl(https_url + "/api/v1/health", HOST,
                 "--resolve", f"{HOST}:{stack.ports['443']}:127.0.0.1") == 200, 60)

    step("create a service and a route, and send traffic through it")
    c.put("services/e2e-backend", {"servers": [{"url": "http://traefik:8080"}]})
    c.put("routers/e2e-route", {"domains": ["app.e2e.test"], "entry_points": ["web"], "service": "e2e-backend"})
    wait_for("the new route to serve traffic", lambda: curl(traefik_url + "/ping", "app.e2e.test") == 200, 60)


def tls_peer(port, name):
    """The certificate Traefik serves for `name` (SNI) on 127.0.0.1:port, as DER bytes."""
    ctx = ssl.create_default_context()
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE
    with socket.create_connection(("127.0.0.1", port), timeout=10) as raw, ctx.wrap_socket(raw, server_hostname=name) as tls:
        return tls.getpeercert(binary_form=True)


def fetch(url, host, *extra):
    """(status, lower-cased response headers) of a request through Traefik."""
    out = run("curl", "-sk", "-o", "/dev/null", "-D", "-", "--max-time", "10", "-H", f"Host: {host}", *extra, url, check=False)
    lines = out.splitlines()
    codes = [line for line in lines if line.startswith("HTTP/")]
    status = int(codes[-1].split()[1]) if codes else 0
    headers = {k.strip().lower(): v.strip() for k, _, v in (line.partition(":") for line in lines[1:]) if v}
    return status, headers


def traefik_api(stack, path):
    """Traefik's own view (its API on the management entrypoint, from inside its container)."""
    out = stack.traefik_exec("wget", "-qO-", "http://127.0.0.1:8080/api/" + path)
    return json.loads(out)


def static_change(stack, c, what, change):
    """Make a static change (it needs a Traefik restart) and wait until Traefik runs with it.
    Where Console may restart Traefik (Docker access), it must do so itself; otherwise Console
    says so (ERR_MANUAL_RESTART_REQUIRED) and the user runs `docker compose restart traefik`."""
    started = lambda: run("docker", "inspect", "-f", "{{.State.StartedAt}}", stack.traefik_container()).strip()
    before = started()
    result = change() or {}
    manual = (result.get("error") or {}).get("code") == "ERR_MANUAL_RESTART_REQUIRED"
    if stack.can_restart:
        if manual:
            raise Failure(f"Console could not restart Traefik for {what}, though this bundle lets it: "
                          f"{(result.get('operation') or {}).get('error_log')}")
        wait_for(f"Console to restart Traefik for {what}", lambda: started() != before, 120, 2)
    elif manual:
        stack.restart_traefik()
    else:
        raise Failure(f"Console reports {what} applied without a restart, but it has no Docker access here")
    wait_for("Traefik healthy after the restart", lambda: traefik_api(stack, "overview"), 90, 3)
    return result


def find(c, kind, name):
    """One object as its page lists it (not every kind has a single-item GET), or None."""
    listed = c.api(kind) or []
    if isinstance(listed, dict):   # e.g. entrypoints: {items, entry_points, protocols}
        listed = listed.get("items") or []
    return next((i for i in listed if i.get("name") == name), None)


def delete(c, kind, name):
    item = find(c, kind, name)
    if item is None:
        raise Failure(f"{kind}/{name} is not listed before deleting it")
    version = item.get("version")
    return c.api(f"{kind}/{name}", method="DELETE", expect=(200, 202, 204),
                 headers={"If-Match": f'"{version}"'} if version else None)


def check_objects(stack, c, http_url, https_port):
    """Create one of everything the pages create, use it through Traefik, back it up, restore, delete."""
    tmp = Path(tempfile.mkdtemp(prefix="e2e-cert-"))
    try:
        run("openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-nodes",
            "-days", "2", "-subj", "/CN=secure.e2e.test", "-addext", "subjectAltName=DNS:secure.e2e.test",
            "-addext", "basicConstraints=critical,CA:FALSE", "-addext", "extendedKeyUsage=serverAuth",
            "-keyout", str(tmp / "key.pem"), "-out", str(tmp / "cert.pem"))
        cert_pem, key_pem = (tmp / "cert.pem").read_text(), (tmp / "key.pem").read_text()
    finally:
        shutil.rmtree(tmp, ignore_errors=True)

    step("entrypoint: add one (static change, Traefik restart) and see Traefik listen on it")
    static_change(stack, c, "the entrypoint",
                  lambda: c.put("entrypoints/e2e-extra", {"name": "e2e-extra", "kind": "http", "protocol": "tcp", "port": 8090}))
    wait_for("Traefik to list the entrypoint", lambda: any(e["name"] == "e2e-extra" for e in traefik_api(stack, "entrypoints")), 60, 3)

    step("resolver: add a Let's Encrypt (staging) resolver and check Traefik restarts with it")
    static_change(stack, c, "the resolver", lambda: c.put("resolvers/e2e-le", {
        "name": "e2e-le", "type": "acme", "environment": "staging", "email": "e2e@example.com",
        "key_type": "EC256", "challenge": "http01", "entry_point": "web", "alternative": 0}))
    if not any(r["name"] == "e2e-le" for r in c.api("resolvers")):
        raise Failure("the resolver is not listed after saving it")

    step("certificate + domain: upload a certificate, make a domain use it, serve it over HTTPS")
    c.put("certificates/e2e-cert", {"purpose": "server", "cert_pem": cert_pem, "key_pem": key_pem})
    c.put("domains/e2e-domain", {"name": "e2e-domain", "main": "secure.e2e.test", "method": "files", "certificate": "e2e-cert"})

    step("middlewares + chain: a headers middleware and a chain using it")
    c.put("middlewares/e2e-headers", {"type": "headers", "spec": {"customResponseHeaders": {"X-E2E": "chained"}}})
    c.put("middlewares/e2e-limit", {"type": "rateLimit", "spec": {"average": 100, "burst": 50}})
    c.put("chains/e2e-chain", {"middlewares": ["e2e-limit", "e2e-headers"]})

    step("route on the domain, through the chain: HTTPS answers with our certificate and the header")
    c.put("routers/e2e-secure", {"domain_name": "e2e-domain", "entry_points": ["websecure"], "service": "e2e-backend",
                                 "middlewares": ["e2e-chain"]})
    want = ssl.PEM_cert_to_DER_cert(cert_pem)
    url = f"https://secure.e2e.test:{https_port}/ping"
    resolve = ("--resolve", f"secure.e2e.test:{https_port}:127.0.0.1")
    wait_for("HTTPS through the chain", lambda: (r := fetch(url, "secure.e2e.test", *resolve))[0] == 200
             and r[1].get("x-e2e") == "chained", 60, 2)
    if tls_peer(https_port, "secure.e2e.test") != want:
        raise Failure("Traefik does not serve the uploaded certificate for secure.e2e.test")
    domain = find(c, "domains", "e2e-domain") or {}
    used = (domain.get("config") or domain).get("used_by") or []
    if "e2e-secure" not in used:
        raise Failure(f"the Domains page does not show the route using the domain: {used}")

    step("snapshot: back up, delete the route, restore it, and it serves again")
    snap = c.api("snapshots", {"name": "e2e", "description": "deploy e2e"}, expect=(200, 201))
    delete(c, "routers", "e2e-secure")
    wait_for("the deleted route to stop serving", lambda: fetch(url, "secure.e2e.test", *resolve)[0] == 404, 60, 2)
    preview = c.api(f"snapshots/{snap['id']}/restore-preview")
    key = secrets.token_hex(16)   # the same key in the header and the body, as the Changes page sends it
    c.api(f"snapshots/{snap['id']}/restore", {"restore_token": preview["restore_token"], "idempotency_key": key},
          expect=(200, 201, 202), headers={"Idempotency-Key": key})
    wait_for("the restored route to serve", lambda: fetch(url, "secure.e2e.test", *resolve)[0] == 200, 90, 2)

    step("delete everything again; Traefik keeps serving the rest")
    for kind, name in (("routers", "e2e-secure"), ("chains", "e2e-chain"), ("middlewares", "e2e-headers"),
                       ("middlewares", "e2e-limit"), ("domains", "e2e-domain"), ("certificates", "e2e-cert")):
        delete(c, kind, name)
        if find(c, kind, name):
            raise Failure(f"{kind}/{name} is still listed after deleting it")
    for kind, name, what in (("resolvers", "e2e-le", "removing the resolver"),
                             ("entrypoints", "e2e-extra", "removing the entrypoint")):
        static_change(stack, c, what, lambda: delete(c, kind, name))
    if any(e["name"] == "e2e-extra" for e in traefik_api(stack, "entrypoints")):
        raise Failure("Traefik still listens on the deleted entrypoint")
    wait_for("the first route to keep serving", lambda: curl(http_url + "/ping", "app.e2e.test") == 200, 60, 2)


def check_crowdsec(stack, c, traefik_url):
    step("CrowdSec is detected")
    status = wait_for("CrowdSec status", lambda: c.api("crowdsec/status", timeout=60), 60)
    if status["engine"]["state"] != "running" or not (status.get("runtime") or {}).get("accessible"):
        raise Failure(f"CrowdSec container not seen through the socket-proxy: {status['engine']}, {status.get('runtime')}")
    step("connect it: Console creates the bouncer key and machine, installs the plugin, restarts Traefik")
    cfg = c.api("crowdsec/config")
    body = {
        "lapi_url": "http://crowdsec:8080",
        "generate_key": True, "lapi_key": secrets.token_hex(32),
        "generate_machine": True, "machine_password": secrets.token_hex(32),
        "protection": {"mode": "managed", "bouncer_mode": "live", "update_max_failure": 0,
                       "http_timeout_seconds": 10, "appsec_enabled": False},
    }
    version = cfg.get("version") or None
    wait_for("the CrowdSec Local API to accept the connection",
             lambda: c.put("crowdsec/connection", body, version), 180, 10)

    def connected():
        s = c.api("crowdsec/status", timeout=60)
        parts = {"lapi": s["lapi"]["state"], "machine": (s.get("machine") or {}).get("state"),
                 "plugin": s["plugin"]["state"], "middleware": s["middleware"]["state"]}
        connected.last = parts
        return s if parts["lapi"] == "ok" and parts["machine"] == "ok" and s["middleware"].get("name") else None
    connected.last = {}
    try:
        status = wait_for("CrowdSec connected", connected, 180, 5)
    except Failure as err:
        raise Failure(f"{err}; last state {connected.last}") from None
    mw = status["middleware"]["name"] + "@file"

    step(f"protect the route with {mw} and check traffic still passes")
    route = c.api("routers/e2e-route")
    c.put("routers/e2e-route", {"domains": ["app.e2e.test"], "entry_points": ["web"], "service": "e2e-backend",
                                "middlewares": [mw]}, route.get("version"))
    wait_for("traffic through the bouncer", lambda: curl(traefik_url + "/ping", "app.e2e.test") == 200, 120, 3)

    step("ban a visitor from Console: Traefik must answer 403 to it, then 200 after unbanning")
    # The visitor is a container on the stack's network, so its address differs from the one
    # the test talks to Console from (Console refuses to ban its own connected peer).
    visitor = f"{stack.project}-visitor"
    run("docker", "run", "-d", "--rm", "--name", visitor, "--network", f"{stack.project}_default",
        "alpine:3.20", "sleep", "600")
    try:
        ip = run("docker", "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", visitor).strip()

        def visit():
            r = subprocess.run(["docker", "exec", visitor, "wget", "-q", "-S", "-O", "/dev/null", "-T", "10",
                                "--header", "Host: app.e2e.test", "http://traefik:8000/ping"],
                               text=True, capture_output=True, timeout=30)
            codes = re.findall(r"HTTP/[\d.]+ (\d{3})", r.stderr)
            return int(codes[-1]) if codes else 0

        wait_for("the visitor to get through", lambda: visit() == 200, 60, 2)
        c.api("crowdsec/decisions", {"ip": ip, "duration": "10m", "reason": "deploy e2e"}, expect=(200, 201))
        # In live mode the bouncer caches each answer for defaultDecisionSeconds (60 s): the visitor's
        # "no decision" from the check above, then the ban. Either change can take a full minute.
        wait_for("the ban to block the visitor", lambda: visit() == 403, 120, 2)
        c.api("crowdsec/decisions/" + ip, method="DELETE", expect=(200, 204))
        wait_for("the unban to let the visitor through", lambda: visit() == 200, 120, 2)
    finally:
        run("docker", "rm", "-f", visitor, check=False)


def check_restart(stack, c, password):
    step("restart Console: the administrator and the route are kept, no new setup token")
    since = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    stack.compose("restart", "console")
    wait_for("Console after restart", lambda: c.api("health").get("status") == "ok")
    c.login("admin", password)
    c.api("routers/e2e-route")
    if TOKEN.search(stack.compose("logs", "--no-color", "--since", since, "console", check=False)):
        raise Failure("a setup token was printed although the administrator exists")


# ---------------------------------------------------------------- bundles

def new_traefik(source, folder, args):
    stack = Stack(source, folder, args)
    password = secrets.token_urlsafe(24)
    try:
        stack.edit()
        stack.first_time()
        step("docker compose up -d")
        stack.up()
        c = Console(f"http://127.0.0.1:{stack.ports['8081']}")
        traefik = f"http://127.0.0.1:{stack.ports['80']}"
        https = f"https://{HOST}:{stack.ports['443']}"
        check_console(stack, c, password, traefik, https)
        check_objects(stack, c, traefik, stack.ports["443"])
        if folder == "traefik-console-crowdsec":
            check_crowdsec(stack, c, traefik)
        check_restart(stack, c, password)
    except BaseException:
        dump(stack)
        raise
    finally:
        if not args.keep:
            stack.down()


def console_only(source, args):
    # "You already run Traefik": a Traefik like the new-Traefik bundle's stands in for the user's.
    host = Stack(source, "traefik-console", args)
    stack = Stack(source, "console-only", args)
    password = secrets.token_urlsafe(24)
    try:
        host.edit()
        host.first_time()
        host.up("traefik")
        traefik = host.compose("ps", "-q", "traefik").strip()
        tname = run("docker", "inspect", "-f", "{{.Name}}", traefik).strip().lstrip("/")
        # The values the file marks "your ...": network, config folder, static file, container name.
        stack.edit([("name: traefik   #", f"name: {host.project}_default   #"),
                    ("source: /srv/traefik ", f"source: {host.dir / 'config/traefik'} "),
                    ("STATIC_FILE: /config/traefik.yml", "STATIC_FILE: /config/static/traefik.yml"),
                    ("TRAEFIK_PROBE_TARGETS: websecure=traefik:443", "TRAEFIK_PROBE_TARGETS: websecure=traefik:8443"),
                    ("TRAEFIK_CONTAINER: traefik ", f"TRAEFIK_CONTAINER: {tname} ")])
        stack.ports = {**host.ports, "8081": stack.ports["8081"]}
        stack.first_time()
        step("docker compose run --rm console preflight")
        if "Preflight passed" not in stack.compose("run", "--rm", "console", "preflight"):
            raise Failure("preflight did not pass")
        step("docker compose up -d")
        stack.up()
        c = Console(f"http://127.0.0.1:{stack.ports['8081']}")
        stack.traefik_owner = host
        check_console(stack, c, password, f"http://127.0.0.1:{host.ports['80']}", "")
        check_objects(stack, c, f"http://127.0.0.1:{host.ports['80']}", host.ports["443"])
        check_restart(stack, c, password)
    except BaseException:
        dump(stack)
        dump(host)
        raise
    finally:
        if not args.keep:
            stack.down()
            host.down()


def dump(stack):
    print(f"\n--- {stack.folder}: docker compose ps", file=sys.stderr)
    print(stack.compose("ps", "-a", check=False), file=sys.stderr)
    for svc in ("console", "traefik", "crowdsec"):
        logs = stack.logs(svc)
        if logs.strip():
            print(f"--- {stack.folder}: last logs of {svc}", file=sys.stderr)
            print(TOKEN.sub("TCS-…", "\n".join(logs.splitlines()[-60:])), file=sys.stderr)
    if stack.args.keep:
        print(f"--- kept: {stack.dir} (docker compose -p {stack.project} …)", file=sys.stderr)


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    src = p.add_mutually_exclusive_group(required=True)
    src.add_argument("--image", help="Console image to test with this checkout's deploy/ files")
    src.add_argument("--release", metavar="TAG", help="test a published release bundle as is (a tag, or 'latest')")
    p.add_argument("--bundle", action="append", choices=BUNDLES, help="only these (default: all)")
    p.add_argument("--local", action="store_true", help="free ports and unique container names, for a busy machine")
    p.add_argument("--keep", action="store_true", help="leave a failed stack running to inspect it")
    args = p.parse_args()

    work = Path(tempfile.mkdtemp(prefix="deploy-e2e-"))
    source = fetch_release(args.release, work) if args.release else ROOT / "deploy"
    failed = []
    for folder in args.bundle or BUNDLES:
        print(f"\n== {folder}", flush=True)
        start = time.time()
        try:
            console_only(source, args) if folder == "console-only" else new_traefik(source, folder, args)
            print(f"PASS {folder} ({time.time() - start:.0f}s)", flush=True)
        except Exception as err:  # noqa: BLE001 — report every bundle
            failed.append(folder)
            print(f"FAIL {folder}: {err}", flush=True)
            if not isinstance(err, Failure):   # a bug in this script, or an API shape it did not expect
                traceback.print_exc()
    shutil.rmtree(work, ignore_errors=True)
    if failed:
        sys.exit(f"\nFailed: {', '.join(failed)}")
    print("\nAll deploy bundles work.")


if __name__ == "__main__":
    main()
