# Probe baselines

The reports contain loopback captures from ESnet iperf3 3.10, 3.11 and 3.22.1 on Darwin arm64. Use the same version on both ends. Run a fresh server for each capture.

```sh
iperf3 -s -1 -B 127.0.0.1 -J -i 0
iperf3 -c 127.0.0.1 -t 1 -b 1M -J -i 0
```

Add `-R` for reverse, `-u -l 1200` for UDP or both. Compare the client with the server's local sender (reverse) or receiver (forward). Store only client version, protocol, reverse flag and end summaries including UDP streams. Remove sockets, addresses, system details and identifiers. Failure inputs deliberately contain malformed JSON.

## Regeneration

From the repository root with Git history, Python 3 and Go available, replay the stored reports through the production HTTP listener from tag 1.3.1 (352f21540be81ff493a2be14d1b5a5d95f018fd4).

```sh
out=$(mktemp -d)
python3 internal/iperf/testdata/baseline.py "$out"
diff -ru internal/iperf/testdata/golden "$out"
go test ./tests/e2e -run TestGolden
```

The generator sorts full exposition lines for target fixture and port 5201. Timing values come from the stored reports. The old exporter logs a shutdown error on termination. New live captures will have different values and must be reviewed before replacing inputs and baselines together.

For these lossless captures the candidate differs in two places. Modern UDP sender jitter comes from sum_sent (zero). A failed UDP run emits the UDP families with zero measurements instead of TCP retransmits. Legacy UDP retains the original stream and aggregate mapping.
