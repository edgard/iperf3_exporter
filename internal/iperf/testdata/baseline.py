"""Reproduce the 1.3.1 probe exposition in an empty output directory."""
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time
from urllib.request import urlopen


def capture(work, output):
    binary = work / "exporter"
    subprocess.run(["go", "build", "-o", binary, "./cmd/iperf3_exporter"],
                   cwd=work, check=True)
    stub = work / "iperf3"
    stub.write_text('#!/bin/sh\nexec cat "$REPORT"\n')
    stub.chmod(0o755)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        addr = "127.0.0.1:%d" % sock.getsockname()[1]
    report = work / "report"
    env = dict(os.environ, PATH=str(work) + os.pathsep + os.environ["PATH"],
               REPORT=str(report))
    service = subprocess.Popen([binary, "--web.listen-address=" + addr], env=env)
    try:
        for _ in range(100):
            if service.poll() is not None:
                raise RuntimeError("baseline exited")
            try:
                with urlopen("http://" + addr + "/ready", timeout=1):
                    break
            except OSError:
                time.sleep(.05)
        for src in sorted(Path(__file__).with_name("reports").glob("*.json")):
            report.write_bytes(src.read_bytes())
            query = "?target=fixture"
            if "-udp" in src.name:
                query += "&udp_mode=true"
            if "-reverse" in src.name:
                query += "&reverse_mode=true"
            with urlopen("http://" + addr + "/probe" + query, timeout=5) as res:
                lines = sorted(res.read().decode().splitlines())
            (output / (src.stem + ".txt")).write_text("\n".join(lines) + "\n")
    finally:
        service.terminate()
        service.wait(timeout=5)


if __name__ == "__main__":
    out = Path(sys.argv[1])
    out.mkdir(exist_ok=True)
    if any(out.iterdir()):
        raise SystemExit("use an empty directory")
    with tempfile.TemporaryDirectory() as tmp:
        archive = subprocess.check_output(
            ["git", "archive", "352f21540be81ff493a2be14d1b5a5d95f018fd4"])
        subprocess.run(["tar", "-xf", "-", "-C", tmp], input=archive, check=True)
        capture(Path(tmp), out)
