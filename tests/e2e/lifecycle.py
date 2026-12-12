"""Exercise the compiled exporter on loopback. Requires Python, PyYAML and OpenSSL."""
import base64
import concurrent.futures
import html
import json
import os
from pathlib import Path
import signal
import socket
import ssl
import subprocess
import sys
import tempfile
import time
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen

import yaml


def address():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return "127.0.0.1:%d" % sock.getsockname()[1]


def fetch(url, context=None, password=None):
    req = Request(url)
    if password:
        token = base64.b64encode(("user:" + password).encode()).decode()
        req.add_header("Authorization", "Basic " + token)
    try:
        with urlopen(req, timeout=40, context=context) as res:
            return res.status, res.read().decode()
    except HTTPError as e:
        return e.code, e.read().decode()


def wait_for(predicate):
    for _ in range(250):
        if predicate():
            return
        time.sleep(.02)
    raise AssertionError("timed out waiting for listener or child")


def start(*flags, secure=False):
    addr = address()
    p = subprocess.Popen([binary, "--web.listen-address=" + addr, *flags],
                         env=env, stderr=subprocess.PIPE, text=True)
    processes.append(p)

    def listening():
        if p.poll() is not None:
            raise AssertionError(p.stderr.read())
        try:
            with socket.create_connection(addr.split(":"), timeout=.2):
                return True
        except OSError:
            return False

    wait_for(listening)
    return p, ("https://" if secure else "http://") + addr


def stop(p, sig=signal.SIGTERM, expected=0):
    p.send_signal(sig)
    log = p.communicate(timeout=36)[1]
    assert p.returncode == expected, log
    return log


def configure_tls():
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                    "-keyout", "key", "-out", "cert", "-days", "1",
                    "-subj", "/CN=localhost", "-addext", "subjectAltName=IP:127.0.0.1"],
                   check=True, stderr=subprocess.DEVNULL)
    Path("web.yml").write_text("""tls_server_config:
  cert_file: cert
  key_file: key
basic_auth_users:
  user: '$2y$04$3oArWfM5sPoK8iA42qlsYe8TtVynHPG8X9lN6h1mleeo5TKLlFOa2'
""")
    return ssl.create_default_context(cafile="cert")


def check_tls():
    ctx = configure_tls()
    p, base = start("--web.config.file=web.yml", "--web.probe-path=/measure",
                    "--web.telemetry-path=/stats", "--web.enable-pprof", secure=True)
    for route in ["/", "/stats", "/ready", "/health", "/debug/pprof/",
                  "/debug/pprof/goroutine?debug=1", "/measure?target=fixture"]:
        url = base + route
        try:
            status, _ = fetch(url.replace("https:", "http:"))
            assert status == 400
        except (URLError, ConnectionError):
            pass
        for password in [None, "wrong"]:
            assert fetch(url, ctx, password)[0] == 401
        if route.startswith("/measure"):
            assert not Path("fixture").exists()
        status, body = fetch(url, ctx, "fixture")
        assert status == 200, (route, status, body)
        if route == "/":
            assert "/measure?target=example.com" in body and "/stats" in body
            example = html.unescape(body.split("scrape_configs:")[1].split("</pre>")[0])
            job = yaml.safe_load("scrape_configs:" + example)["scrape_configs"][0]
            assert job["metrics_path"] == "/measure" and "bind" in example
    metrics = fetch(base + "/stats", ctx, "fixture")[1]
    assert "iperf3_exporter_errors_total 0" in metrics
    assert "iperf3_exporter_duration_seconds_count 1" in metrics
    assert "Implicit profiling" not in stop(p)


def check_cli():
    for flag in ["--web.probe-path=/metrics", "--web.telemetry-path=/health",
                 "--web.probe-path=missing", "--web.probe-path=/wild/{id}",
                 "--web.probe-path=/debug/pprof/heap", "--iperf3.timeout=0s",
                 "--iperf3.max-concurrent-probes=-1"]:
        proc = subprocess.run([binary, flag], env=env, timeout=5,
                              capture_output=True, text=True)
        assert proc.returncode == 1 and "Invalid configuration" in proc.stderr, flag
    other = address()
    p, base = start("--web.listen-address=" + other, "--log.level=unknown", "--log.format=json")
    for url in [base, "http://" + other]:
        for _ in range(2):
            assert fetch(url + "/debug/pprof/")[0] == 200
    log = stop(p, signal.SIGINT)
    assert log.count("Implicit profiling") == 1 and "using info" in log
    for line in log.splitlines():
        json.loads(line)
    p, base = start("--no-web.enable-pprof", "--log.level=error", "--log.format=bogus",
                    "--iperf3.timeout=1s")
    assert fetch(base + "/probe?target=x")[0] == 400
    for route in ["/debug/pprof/", "/debug/pprof/heap"]:
        assert fetch(base + route)[0] == 404
    log = stop(p)
    assert "using logfmt" in log and "Implicit profiling" not in log


def check_executable():
    p, base = start("--iperf3.timeout=1.4s")
    for exists in [True, False]:
        if exists:
            stub.chmod(0o644)
        else:
            stub.rename("hidden")
        assert fetch(base + "/health")[0] == 503
        assert fetch(base + "/ready")[0] == fetch(base + "/metrics")[0] == 200
        assert 'iperf3_up{port="5201",target="x"} 0' in fetch(base + "/probe?target=x")[1]
        failed = subprocess.run([binary], env=env, timeout=5, capture_output=True)
        assert failed.returncode == 1 and b"command not found" in failed.stderr
    Path("hidden").rename(stub)
    stub.chmod(0o755)
    assert fetch(base + "/health")[0] == 200
    assert 'iperf3_up{port="5201",target="x"} 1' in fetch(base + "/probe?target=x")[1]
    stop(p)


def check_drain(force):
    p, base = start("--iperf3.timeout=90s")
    names = ["short"] + (["long1", "long2"] if force else [])
    with concurrent.futures.ThreadPoolExecutor() as pool:
        futures = [pool.submit(fetch, base + "/probe?target=" + n) for n in names]
        wait_for(lambda: all(Path(n).exists() for n in names))
        p.terminate()
        if force:
            time.sleep(.1)
            p.send_signal(signal.SIGINT)
        assert 'iperf3_up{port="5201",target="short"} 1' in futures[0].result()[1]
        p.communicate(timeout=34)
        assert p.returncode == int(force)
        for n in names:
            try:
                os.kill(int(Path(n).read_text()), 0)
            except ProcessLookupError:
                Path(n).unlink()
            else:
                raise AssertionError("orphaned child")


binary = str(Path(sys.argv[1]).resolve())
processes = []
with tempfile.TemporaryDirectory() as work:
    os.chdir(work)
    env = dict(os.environ, PATH=work)
    stub = Path("iperf3")
    stub.write_text("""#!/bin/sh
echo $$ > "$7"
case "$7" in
  short) /bin/sleep 1 ;;
  long*) exec /bin/sleep 75 ;;
esac
echo '{"end":{"sum_sent":{"bytes":1,"seconds":1},"sum_received":{"bytes":1,"seconds":1}}}'
""")
    stub.chmod(0o755)
    try:
        check_cli()
        check_tls()
        check_executable()
        check_drain(False)
        check_drain(True)
        print("Lifecycle checks passed")
    finally:
        for proc in processes:
            if proc.poll() is None:
                proc.terminate()
                proc.wait(timeout=35)
