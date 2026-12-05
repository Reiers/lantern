# M3 - Lantern pure-Go PDP chain path vs Lotus

**Status:** both benchmark runs are captured locally now. Lantern ran on node2. Lotus ran on mini, and the run dir is in `docs/bench-runs/`. The framing stays Lotus-first, not Forest.

## Why this benchmark

A storage provider choosing a Filecoin chain backend for Curio-PDP needs numbers on four axes:

1. Chain read performance under PDP load
2. Head freshness
3. Prove success rate
4. Resource footprint

This page is the evidence base. Methodology, raw data, and the harness that produced the numbers are all public. Any operator can re-run on their own hardware and challenge the results.

## Reference implementation

**Lotus** is the reference.

Why Lotus, not Forest:

- This report is about Lantern's pure-Go replacement for the Rust FFI stack underneath the Lotus ecosystem, not a cross-language bake-off.
- Lotus is the operator-default full-node baseline for the Curio / PDP world view this milestone is written against.
- Forest was the wrong comparison frame for the actual product story here, since it changes the question from "pure-Go replacement inside the Lotus ecosystem" into "Go vs Rust".

## How to read this page

- Everything here is reproducible with `scripts/bench/` ([README](../scripts/bench/README.md)).
- Each metric is meant to be measured on the same host, same Curio-PDP binary, same calibration day, with the backend swapped between runs.
- Raw inputs (curioburst.json, proverate.json, footprint.csv, env.json) for each run live under `docs/bench-runs/`.
- Where Lantern is faster, we say so. Where Lotus is faster or equivalent, we say so too.

## Rig

| | Lantern run | Lotus run |
|---|---|---|
| Run shape | same-host, Curio-PDP and Lantern both on node2 | cross-host, Curio-PDP on node2 and Lotus RPC on mini |
| Host | node2 (dual Xeon E5-2667v2, 60 GiB RAM, 3.6 TB NVMe, Ubuntu) | mini (M5 Pro, 24 GiB RAM, Lotus RPC on 10.20.0.183:1234) |
| Backend version | Lantern v1.10.1 | Lotus v1.39.1 |
| Curio-PDP version | filecoin/curio-pdp:calibnet (skiff, built from curio main) | same |
| Reference cross-check endpoint | api.calibration.node.glif.io | same |
| Window | 2026-12-03 21:47Z to 2026-12-04 01:47Z | 2026-12-04 22:59Z to 2026-12-05 00:59Z |
| Active PDP data sets on provider 56 | 22-28 during the window | 22-28 during the window |
| Yugabyte database | shared across both runs (provider 56 production DB) | same |

## Results

### 1. Chain read burst latency (curioburst)

| Method | Lantern p50 | Lantern p99 | Lantern err% | Lotus p50 | Lotus p99 | Lotus err% |
|---|---:|---:|---:|---:|---:|---:|
| `eth_call getNextChallengeEpoch` | 10.8 | 508.0 | 0.00 | 65.5 | 110.7 | 0.00 |
| `eth_call getDataSetLeafCount` | 10.8 | 508.1 | 0.00 | 65.4 | 111.7 | 0.00 |
| `eth_call getChallengeRange` | 10.8 | 508.5 | 0.00 | 65.6 | 108.7 | 0.00 |
| `eth_getBlockByNumber latest` | 16.1 | 562.6 | 0.00 | 33.6 | 85.5 | 0.00 |
| `eth_blockNumber` | 9.9 | 18.9 | 0.00 | 22.8 | 83.6 | 0.00 |
| `eth_getTransactionReceipt` | 11.4 | 22.7 | 0.00 | 36.8 | 92.7 | 0.00 |
| `Filecoin.StateGetRandomnessDigestFromBeacon` | 1.4 | 7.3 | 0.63 | 8.1 | 39.8 | 0.00 |

Correctness on the completed Lantern and Lotus windows: 0 view mismatches vs reference on both runs.

### 2. Head freshness

Sampled every 5 seconds over the full window. Curio's own Chain page flags a backend "slow" at head age >= 45 s (1.5 epochs) and "behind" at >= 150 s (5 epochs).

| | Lantern | Lotus |
|---|---:|---:|
| Head age p50 | 16.0s | 17.9s |
| Head age p95 | 26.0s | 27.9s |
| Head age max | 56.1s | 57.9s |
| Samples >= 45s (Curio "slow") | 9 | 6 |
| Epochs behind reference (mode) | -1 | -1 |

### 3. Prove outcomes

All Curio-PDP eth sends with `send_reason` in `pdp-prove`, `settleRail`, `pdp-settle`, `pdp-add-root`, `pdp-remove-root` in the window.

| | Lantern | Lotus |
|---|---:|---:|
| Total sent | 201 | 64 |
| Confirmed | 97 | 45 |
| Reverted | 60 | 0 |
| Unbroadcast | 0 | 0 |
| Pending at window end | 44 | 19 |

Revert causes (Lantern):

- confirmed: 60

Revert causes (Lotus):

- none in this window

### 4. Resource footprint

The Lotus run dir as captured locally did not include `footprint.csv`, so the Lotus column below is a live post-run spot sample from the daemon that served the benchmark, not a captured window artifact.

| | Lantern | Lotus |
|---|---:|---:|
| RSS p50 | 4.25 GB | 1.84 GB |
| RSS p95 | 4.87 GB | 1.85 GB |
| RSS peak | 5.16 GB | 1.85 GB |
| CPU p50 | 7.5% | 0.4% |
| CPU p95 | 168.3% | 4.2% |
| CPU peak | 210.8% | 15.4% |
| Data dir size (snapshot + chain state) | +0.00 GB over the window | not captured in run dir |

## Honest limits

See [scripts/bench/README.md § Honest limits](../scripts/bench/README.md#honest-limits). Short version:

- Calibration-only; mainnet numbers would add confounds the harness cannot control for.
- One operator (provider 56). A different operator with a different number of data sets and a different wallet balance will see different absolute numbers.
- One window per backend. Day-to-day calibration variability is real; see the per-hour breakdown in `proverate.json` for intra-window noise.
- The backend swap is not side-by-side. Lantern and Lotus run in different windows, and the Lotus window is shorter, so compare shape more than raw wall-clock totals.
- The hardware is asymmetric. Lantern ran on the node2 Xeon box. Lotus ran on the mini M5 Pro, and the chain RPC itself was cross-host over the LAN.
- The LAN hop between skiff and Lotus adds about 1-3 ms of RTT, which is small but not zero.
- Lotus took about 17 hours of operator time to get to a clean captured run, across 3 docker crash attempts, 1 CPU ISA mismatch on the prebuilt binary, and a build-from-source path that needed pkg-config, libhwloc, and libOpenCL fixes before it would even boot.
- The Lotus run dir is captured, but it still lacks `footprint.csv`. The footprint row above is a live spot sample from the daemon, not a benchmark-window CSV.
- Forest is retired from the public framing for this milestone. The report is Lotus-first because that is the actual comparison the product story needs.

## How to challenge these numbers

```sh
git clone https://github.com/Reiers/lantern
cd lantern/scripts/bench
# Follow README.md "Paired run".
```

Submit your run dirs in a GitHub issue; we'll try to reproduce and update this page.

## Changelog

- Draft assembled on 2026-12-04 from the completed Lantern run on node2.
- Lotus reframing corrected from the earlier Forest draft.
- Lotus run captured on 2026-12-05 from the mini-backed Lotus window and copied into `docs/bench-runs/`.
