# M3 — Lantern pure-Go PDP chain path vs reference implementation

**Status:** work in progress. Numbers below are placeholders until the paired run completes. This page will be updated with final numbers and raw run directories under `docs/bench-runs/` before the milestone is marked delivered.

## Why this benchmark

A storage provider choosing a Filecoin chain backend for Curio-PDP needs numbers on four axes:

1. Chain read performance under PDP load
2. Head freshness
3. Prove success rate
4. Resource footprint

This page is the evidence base. Methodology, raw data, and the harness that produced the numbers are all public. Any operator can re-run on their own hardware and challenge the results.

## Reference implementation

**Forest** (ChainSafe, Rust) is the reference. Reasons:

- It is what the stock `filecoin/curio-pdp` compose stack ships with by default. Operators who pick Lantern are, in the overwhelming majority, picking it in place of Forest, not in place of Lotus.
- Forest and Lantern are both lightweight Filecoin chain nodes: single binary, chain-only, designed to sit behind Curio-PDP without carrying the full miner/market stack. That makes the comparison apples-to-apples on the dimensions that actually matter to a Curio-PDP operator.
- Lotus is a heavier full-node that most Curio-PDP operators do not run for this role. Comparing Lantern against Lotus would answer a question nobody is asking.

A separate Lotus comparison may be added later if operator demand is there.

## How to read this page

- Everything here is reproducible with `scripts/bench/` ([README](../scripts/bench/README.md)).
- Each metric lists Lantern and Forest side by side, measured on **the same host, same Curio-PDP binary, same calibration day**, with the backend swapped between runs.
- Raw inputs (curioburst.json, proverate.json, footprint.csv, env.json) for each run live under `docs/bench-runs/`.
- Where Lantern is faster, we say so. Where Forest is faster or equivalent, we say so too.

## Rig

| | Lantern run | Forest run |
|---|---|---|
| Host | node2 (dual Xeon E5-2667v2, 60 GiB RAM, 3.6 TB NVMe, Ubuntu) | same |
| Backend version | Lantern v1.10.1 | Forest 0.40.0 |
| Curio-PDP version | filecoin/curio-pdp:calibnet (skiff, built from curio main) | same |
| Reference cross-check endpoint | api.calibration.node.glif.io | same |
| Window | TBD | TBD |
| Active PDP data sets on provider 56 | TBD | TBD |
| Yugabyte database | shared across both runs (provider 56 production DB) | same |

## Results

### 1. Chain read burst latency (curioburst)

Per-method latency and error rate across the eth_* calls Curio-PDP fires on every new head, plus the per-prove-task `Filecoin.StateGetRandomnessDigestFromBeacon`.

| Method | Lantern p50 | Lantern p99 | Lantern err% | Forest p50 | Forest p99 | Forest err% |
|---|---:|---:|---:|---:|---:|---:|
| `eth_call getNextChallengeEpoch` | TBD | TBD | TBD | TBD | TBD | TBD |
| `eth_call getDataSetLeafCount` | TBD | TBD | TBD | TBD | TBD | TBD |
| `eth_call getChallengeRange` | TBD | TBD | TBD | TBD | TBD | TBD |
| `eth_getBlockByNumber latest` | TBD | TBD | TBD | TBD | TBD | TBD |
| `eth_blockNumber` | TBD | TBD | TBD | TBD | TBD | TBD |
| `eth_getTransactionReceipt` | TBD | TBD | TBD | TBD | TBD | TBD |
| `Filecoin.StateGetRandomnessDigestFromBeacon` | TBD | TBD | TBD | TBD | TBD | TBD |

Correctness: both backends were pinned to their own head block and the per-set view calls compared against the reference node. TBD view mismatches out of TBD calls on Lantern, TBD on Forest.

### 2. Head freshness

Sampled every 5 seconds over the full window. Curio's own Chain page flags a backend "slow" at head age >= 45 s (1.5 epochs) and "behind" at >= 150 s (5 epochs).

| | Lantern | Forest |
|---|---:|---:|
| Head age p50 | TBD | TBD |
| Head age p95 | TBD | TBD |
| Head age max | TBD | TBD |
| Samples >= 45s (Curio "slow") | TBD | TBD |
| Epochs behind reference (mode) | TBD | TBD |

### 3. Prove outcomes

All Curio-PDP eth sends with `send_reason` in `pdp-prove`, `settle-rail`, `pdp-settle`, `pdp-add-root`, `pdp-remove-root` in the window.

| | Lantern | Forest |
|---|---:|---:|
| Total sent | TBD | TBD |
| Confirmed | TBD | TBD |
| Reverted | TBD | TBD |
| Unbroadcast | TBD | TBD |
| Pending at window end | TBD | TBD |

Revert causes (Lantern):

- TBD

Revert causes (Forest):

- TBD

### 4. Resource footprint

30-second samples of the backend process over the full window.

| | Lantern | Forest |
|---|---:|---:|
| RSS p50 | TBD | TBD |
| RSS p95 | TBD | TBD |
| RSS peak | TBD | TBD |
| CPU p50 | TBD | TBD |
| CPU p95 | TBD | TBD |
| CPU peak | TBD | TBD |
| Data dir size (snapshot + chain state) | TBD | TBD |

## Honest limits

See [scripts/bench/README.md § Honest limits](../scripts/bench/README.md#honest-limits). Short version:

- Calibration-only; mainnet numbers would add confounds the harness cannot control for.
- One operator (provider 56). A different operator with a different number of data sets and a different wallet balance will see different absolute numbers.
- One window per backend. Day-to-day calibration variability is real; see the per-hour breakdown in `proverate.json` for intra-window noise.
- We swap the backend by stopping one and starting the other on the same host, sharing the Yugabyte database and PDP data set state. A production operator typically runs one backend at a time anyway, so this is the operator-realistic shape, but a cold cache on the just-started backend is visible in the first few minutes (handled by curioburst `-warmup 3`).
- Forest's snapshot download is excluded from footprint (one-time cost, not steady-state). Lantern has no snapshot: initial sync time is reported separately.

## How to challenge these numbers

```sh
git clone https://github.com/Reiers/lantern
cd lantern/scripts/bench
# Follow README.md "Paired run".
```

Submit your run dirs in a GitHub issue; we'll try to reproduce and update this page.

## Changelog

- TBD (first publication): initial paired run on TBD, Lantern v1.10.1 vs Forest 0.40.0 on node2.
