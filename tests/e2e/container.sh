#!/usr/bin/env bash
# Exercise packaged iperf3 in the same network namespace as the exporter.
set -euo pipefail
image=$1
arch=$2
id=$(docker run --platform "linux/$arch" -d -p 127.0.0.1::9579 "$image")
work=$(mktemp -d)
trap 'docker rm -f "$id" >/dev/null; rm -rf "$work"' EXIT
base="http://$(docker port "$id" 9579/tcp | head -1)"
curl -fsS --max-time 5 --retry 10 --retry-all-errors --retry-delay 1 "$base/health"
docker exec "$id" sh -ec 'test "$(id -u)" != 0; test "$(readlink /proc/1/exe)" = /iperf3_exporter || grep -aq iperf3_exporter /proc/1/cmdline; iperf3 --version'
docker exec -d "$id" iperf3 -s -B 127.0.0.1
sleep 1
for udp in false true; do
  for reverse in false true; do
    curl -fsS --max-time 15 "$base/probe?target=127.0.0.1&period=1s&bitrate=1M&udp_mode=$udp&reverse_mode=$reverse" > "$work/metrics"
    grep -E '^iperf3_up\{.*\} 1$' "$work/metrics"
    for role in sent received; do
      awk -v metric="iperf3_${role}_bytes{" 'index($1,metric)==1 && $2>0 {ok=1} END {exit !ok}' "$work/metrics"
    done
    if [[ $udp == true ]]; then
      grep '^iperf3_received_packets{' "$work/metrics"
      grep '^iperf3_sent_jitter_ms{.*} 0$' "$work/metrics"
    else
      grep '^iperf3_retransmits{' "$work/metrics"
    fi
  done
done
curl -fsS --max-time 15 "$base/probe?target=127.0.0.1&period=3s&bitrate=1M" > "$work/final" &
request=$!
active=false
for i in {1..30}; do
  if docker exec "$id" sh -c 'ps w | grep -q "[i]perf3 -J"'; then
    active=true
    break
  fi
  sleep .05
done
[[ $active == true ]] || { echo "No active probe observed before shutdown" >&2; exit 1; }
kill -0 "$request"
# Bound the wait and fail below if Docker had to force termination.
docker stop --signal TERM --timeout 35 "$id" >/dev/null
wait "$request"
grep -E '^iperf3_up\{.*\} 1$' "$work/final"
test "$(docker wait "$id")" = 0
