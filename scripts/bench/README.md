# Lantern benchmark harness

A public, reproducible, contestable benchmark harness for Lantern's pure-Go
PDP chain path against Lotus, the reference Filecoin chain backend in this
report.

The harness is adversarial by design: any operator can re-run it on their own
hardware against their own Lantern build and their own Lotus build, and
challenge the numbers in this repo. We publish our rig, our runs, and our
JSON.

## What it measures (operator dimensions)

A storage provider running Curio-PDP chooses a chain backend on four axes:

1. **Chain read performance under PDP load** - how fast the chain node
   answers the burst of `eth_call` / `eth_getTransactionReceipt` /
   `eth_getBlockByNumber` / `Filecoin.StateGetRandomnessDigestFromBeacon`
   calls a stock Curio-PDP fires at it on every new head, and how often those
   calls fail with timeouts or torn connections.
2. **Head freshness** - how far behind wall clock and behind a reference
   node the backend's head sits over the window. Curio's own Chain page
   flags a backend "slow" at >= 45 s and "behind" at >= 150 s head age.
3. **Prove success rate** - of all PDP prove tasks Curio ran against this
   backend in the window, how many succeeded, how many failed before
   broadcast, and how many reverted on chain, bucketed by cause.
4. **Resource footprint** - peak and p95 RSS, CPU%, and disk growth of the
   backend process under the same workload.

## Why Lotus (not Forest) as the reference

Lotus is the comparison that matches the actual product story here. Lantern is
replacing the Rust FFI heavy parts of the Lotus ecosystem with a pure-Go chain
backend, so the report needs to read as "Lantern vs Lotus" instead of "Go vs
Rust".

Forest is a separate client and a useful historical note, but it is not the
primary reference for M3.

## Harness layout

- [`curioburst/`](./curioburst) - the chain read-burst replay. Reproduces the
  exact call shape Curio-PDP fires per head, over one shared go-ethereum
  websocket client (like `deps.GetEthClient`), with per-method latency,
  error bucketing, optional head-lag sampling, pinned-block correctness
  verification against a reference, and a websocket keepalive probe.
- [`proverate/`](./proverate) - scrapes Curio-PDP's YugabyteDB
  (`message_waits_eth`, `pdp_proofset_root_hashes`, `pdp_proofsets`) for
  prove task outcomes in a window, with per-cause revert bucketing.
- [`footprint/`](./footprint) - a shell sampler that snapshots `docker
  stats`, `/proc/<pid>/status`, and the backend data dir size every 30 s
  to a CSV.
- [`paired-run.sh`](./paired-run.sh) - the orchestrator that runs
  all three tools for N hours against whatever `$CHAIN_BACKEND` currently
  serves the Curio-PDP under test, writes a timestamped output dir, and
  emits a markdown + JSON summary.
- [`swap-backend.sh`](./swap-backend.sh) - flips the Curio-PDP chain
  backend for the benchmark stack and waits for `/pdp/ping` 200 before
  returning. The report uses Lantern for the pure-Go run and Lotus for the
  reference run.

## How to reproduce a comparison

The comparison is: **same Curio-PDP binary, same hardware, same calibration
 day, two chain backends (Lantern and Lotus).** Run A, swap the backend, run
B, compare the two output dirs.

### Prerequisites

- A Curio-PDP node proving on Filecoin calibration against one or more data
  sets. If you do not have one, follow [`RUN-PDP.md`](../../RUN-PDP.md).
- Both chain backends locally reachable (default endpoints):
  - Lantern: `ws://127.0.0.1:1234/rpc/v1` (or `172.17.0.1:1234` from
    inside a container; this is what Curio talks to via `FULLNODE_API_INFO`)
  - Lotus: `http://127.0.0.1:1235/rpc/v1` in the node2 lab setup used for
    the M3 report.
- A reference endpoint used only to pick live data sets and verify view
  correctness (default: `https://api.calibration.node.glif.io/rpc/v1`).
- Go 1.25+ (for `curioburst` and `proverate`).
- `psql` (Postgres-wire, for `proverate` against YugabyteDB), or
  `docker exec <ysqlsh-container>` via `YSQLSH_CMD`.

### Paired run

```sh
# Run A: Curio-PDP pointed at Lantern
./swap-backend.sh lantern
export CHAIN_BACKEND=lantern
export CHAIN_RPC=ws://127.0.0.1:1234/rpc/v1
./paired-run.sh 12h ./runs/$(date -u +%Y%m%dT%H%M)_lantern

# Swap. Point Curio-PDP at Lotus, keep everything else.
./swap-backend.sh lotus

# Run B: same Curio-PDP, same host, Lotus backend
export CHAIN_BACKEND=lotus
export CHAIN_RPC=http://127.0.0.1:1235/rpc/v1
./paired-run.sh 12h ./runs/$(date -u +%Y%m%dT%H%M)_lotus
```

Each run dir contains:

- `curioburst.json` - per-method latency + head-lag summary
- `proverate.json` - prove outcomes by bucket, per-hour timeseries
- `footprint.csv` - 30-second samples of RSS, CPU%, disk
- `summary.md` - human-readable rollup
- `env.json` - git SHA of Lantern/Lotus/Curio, kernel, CPU model, memory

### Challenge our numbers

If you re-run this harness and get materially different numbers:

1. Open an issue at <https://github.com/Reiers/lantern/issues/new/choose>
   with the two run dirs attached (they're small, < 1 MB each).
2. Include your `env.json` so we can see hardware and binary SHAs.
3. We will try to reproduce on our rig and update the published numbers.

## Published runs

Our current draft run lives in [`docs/M3-BENCHMARK.md`](../../docs/M3-BENCHMARK.md)
with the raw `runs/` dirs committed alongside, including the Lotus capture in
`docs/bench-runs/20261204T225943Z_lotus_v1.39.1/`.

## Honest limits

- The read-burst replay uses the real PDPVerifier proxy on calibration, but
  the pending receipt poll mixes 4 real and 4 unknown tx hashes. Changing
  that mix changes the `eth_getTransactionReceipt` numbers.
- Prove rate depends on what the calibration network is doing that day
  (challenge beacon availability, gas base fee spikes, other providers
  spamming the mempool). Two runs on different days are not directly
  comparable. The paired-run script is specifically designed to minimise
  this by running both backends through the same proving periods on
  consecutive windows.
- Footprint is wall-clock, not amortised. A backend that defers work (GC,
  compaction) may look lighter in a 1-hour window than in a 24-hour one.
- Forest is not the primary reference in this milestone. Lotus is.
- The published draft now has both runs captured locally. The Lotus run dir in
  this workspace still lacks `footprint.csv`, so the report calls that out
  explicitly instead of inventing a benchmark-window footprint.
