# Lantern benchmark harness

A public, reproducible, contestable benchmark harness for Lantern's pure-Go
PDP chain path against a reference Forest-backed Curio-PDP node.

The harness is adversarial by design: any operator can re-run it on their own
hardware against their own Lantern build and their own Forest build, and
challenge the numbers in this repo. We publish our rig, our runs, and our
JSON.

## What it measures (operator dimensions)

A storage provider running Curio-PDP chooses a chain backend on four axes:

1. **Chain read performance under PDP load** — how fast the chain node
   answers the burst of `eth_call` / `eth_getTransactionReceipt` /
   `eth_getBlockByNumber` / `Filecoin.StateGetRandomnessDigestFromBeacon`
   calls a stock Curio-PDP fires at it on every new head, and how often those
   calls fail with timeouts or torn connections.
2. **Head freshness** — how far behind wall clock and behind a reference
   node the backend's head sits over the window. Curio's own Chain page
   flags a backend "slow" at >= 45 s and "behind" at >= 150 s head age.
3. **Prove success rate** — of all PDP prove tasks Curio ran against this
   backend in the window, how many succeeded, how many failed before
   broadcast, and how many reverted on chain, bucketed by cause
   (`ProvingPeriodPassed`, `settleRail exit 7`, out-of-gas, other).
4. **Resource footprint** — peak and p95 RSS, CPU%, and disk growth of the
   backend process under the same workload.

## Why Forest (not Lotus) as the reference

Forest is what the stock `filecoin/curio-pdp` compose stack ships with by
default. Operators who pick Lantern are, in practice, picking it in place of
Forest, not in place of Lotus. Forest and Lantern are both lightweight
chain-only Filecoin nodes designed to sit behind Curio-PDP without carrying
the full miner/market stack. That is the apples-to-apples comparison a
Curio-PDP operator actually makes.

Lotus is a heavier full-node that most Curio-PDP operators do not run for
this role. A Lantern-vs-Lotus run could be added later if operator demand
is there, but it is not what this harness is primarily aimed at.

## Harness layout

- [`curioburst/`](./curioburst) — the chain read-burst replay. Reproduces
  the exact call shape Curio-PDP fires per head, over one shared go-ethereum
  websocket client (like `deps.GetEthClient`), with per-method latency,
  error bucketing, optional head-lag sampling, pinned-block correctness
  verification against a reference, and a websocket keepalive probe.
- [`proverate/`](./proverate) — scrapes Curio-PDP's YugabyteDB
  (`message_waits_eth`, `pdp_proofset_root_hashes`, `pdp_proofsets`) for
  prove task outcomes in a window, with per-cause revert bucketing.
- [`footprint/`](./footprint) — a shell sampler that snapshots `docker
  stats`, `/proc/<pid>/status`, and the backend data dir size every 30 s
  to a CSV.
- [`paired-run.sh`](./paired-run.sh) — the orchestrator that runs
  all three tools for N hours against whatever `$CHAIN_BACKEND` currently
  serves the Curio-PDP under test, writes a timestamped output dir, and
  emits a markdown + JSON summary.
- [`swap-backend.sh`](./swap-backend.sh) — flips the Curio-PDP chain
  backend between Lantern and Forest in the stock skiff docker-compose
  stack by overlaying `docker-compose.lantern.yaml` or
  `docker-compose.calibnet.yaml` and restarting skiff. Waits for
  `/pdp/ping` 200 before returning.

## How to reproduce a comparison

The comparison is: **same Curio-PDP binary, same hardware, same calibration
day, two chain backends (Lantern and Forest).** Run A, swap the backend, run
B, compare the two output dirs.

### Prerequisites

- A Curio-PDP node proving on Filecoin calibration against one or more data
  sets. If you do not have one, follow [`RUN-PDP.md`](../../RUN-PDP.md).
- Both chain backends locally reachable (default endpoints):
  - Lantern: `ws://127.0.0.1:1234/rpc/v1` (or `172.17.0.1:1234` from
    inside a container; this is what Curio talks to via `FULLNODE_API_INFO`)
  - Forest: `http://forest:2345/` (Compose DNS, bundled Forest service
    from the skiff stack; the entrypoint auto-builds `FULLNODE_API_INFO`
    from the Forest admin token when unset)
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

# Swap. Point Curio-PDP at Forest, keep everything else.
./swap-backend.sh forest

# Run B: same Curio-PDP, same host, Forest backend
export CHAIN_BACKEND=forest
export CHAIN_RPC=http://127.0.0.1:2345/
./paired-run.sh 12h ./runs/$(date -u +%Y%m%dT%H%M)_forest
```

Each run dir contains:

- `curioburst.json` — per-method latency + head-lag summary
- `proverate.json` — prove outcomes by bucket, per-hour timeseries
- `footprint.csv` — 30-second samples of RSS, CPU%, disk
- `summary.md` — human-readable rollup
- `env.json` — git SHA of Lantern/Forest/Curio, kernel, CPU model, memory

### Challenge our numbers

If you re-run this harness and get materially different numbers:

1. Open an issue at <https://github.com/Reiers/lantern/issues/new/choose>
   with the two run dirs attached (they're small, < 1 MB each).
2. Include your `env.json` so we can see hardware and binary SHAs.
3. We will try to reproduce on our rig and update the published numbers.

## Published runs

Our reference runs live in [`docs/M3-BENCHMARK.md`](../../docs/M3-BENCHMARK.md)
with the raw `runs/` dirs committed alongside.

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
- Forest's one-time snapshot download is excluded from footprint (it is
  startup cost, not steady-state). Lantern has no snapshot and reports
  initial sync time separately.
- No mainnet numbers in the published M3 report. Mainnet introduces too
  many confounds the harness cannot control for (real client traffic,
  commercial SLAs, operator-specific wallet setup). Lantern is proving on
  mainnet (provider 50, data set 1802+) for correctness evidence; we do not
  claim it is faster or cheaper than Forest on mainnet.
