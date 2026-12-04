# M3 - Lantern pure-Go PDP chain path vs Lotus

**Status:** draft assembled from the completed Lantern run on node2. The recovered workspace does not contain a Lotus run dir yet, so the Lotus column is still pending capture in this snapshot. The framing is corrected here anyway: Lotus is the reference, Forest is not.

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
| Host | node2 (dual Xeon E5-2667v2, 60 GiB RAM, 3.6 TB NVMe, Ubuntu) | same |
| Backend version | Lantern v1.10.1 | pending capture |
| Curio-PDP version | filecoin/curio-pdp:calibnet (skiff, built from curio main) | same |
| Reference cross-check endpoint | api.calibration.node.glif.io | same |
| Window | 2026-12-03 21:47Z to 2026-12-04 01:47Z | pending capture |
| Active PDP data sets on provider 56 | 22-28 during the window | same |
| Yugabyte database | shared across both runs (provider 56 production DB) | same |

## Results

### 1. Chain read burst latency (curioburst)

| Method | Lantern p50 | Lantern p99 | Lantern err% | Lotus p50 | Lotus p99 | Lotus err% |
|---|---:|---:|---:|---:|---:|---:|
| `eth_call getNextChallengeEpoch` | 10.8 | 508.0 | 0.00 | pending | pending | pending |
| `eth_call getDataSetLeafCount` | 10.8 | 508.1 | 0.00 | pending | pending | pending |
| `eth_call getChallengeRange` | 10.8 | 508.5 | 0.00 | pending | pending | pending |
| `eth_getBlockByNumber latest` | 16.1 | 562.6 | 0.00 | pending | pending | pending |
| `eth_blockNumber` | 9.9 | 18.9 | 0.00 | pending | pending | pending |
| `eth_getTransactionReceipt` | 11.4 | 22.7 | 0.00 | pending | pending | pending |
| `Filecoin.StateGetRandomnessDigestFromBeacon` | 1.4 | 7.3 | 0.63 | pending | pending | pending |

Correctness on the completed Lantern window: 0 view mismatches vs reference.

### 2. Head freshness

Sampled every 5 seconds over the full window. Curio's own Chain page flags a backend "slow" at head age >= 45 s (1.5 epochs) and "behind" at >= 150 s (5 epochs).

| | Lantern | Lotus |
|---|---:|---:|
| Head age p50 | 16.0s | pending |
| Head age p95 | 26.0s | pending |
| Head age max | 56.1s | pending |
| Samples >= 45s (Curio "slow") | 9 | pending |
| Epochs behind reference (mode) | -1 | pending |

### 3. Prove outcomes

All Curio-PDP eth sends with `send_reason` in `pdp-prove`, `settleRail`, `pdp-settle`, `pdp-add-root`, `pdp-remove-root` in the window.

| | Lantern | Lotus |
|---|---:|---:|
| Total sent | 201 | pending |
| Confirmed | 97 | pending |
| Reverted | 60 | pending |
| Unbroadcast | 0 | pending |
| Pending at window end | 44 | pending |

Revert causes (Lantern):

- confirmed: 60

### 4. Resource footprint

30-second samples of the backend process over the full window.

| | Lantern | Lotus |
|---|---:|---:|
| RSS p50 | 4.25 GB | pending |
| RSS p95 | 4.87 GB | pending |
| RSS peak | 5.16 GB | pending |
| CPU p50 | 7.5% | pending |
| CPU p95 | 168.3% | pending |
| CPU peak | 210.8% | pending |
| Data dir size (snapshot + chain state) | +0.00 GB over the window | pending |

## Honest limits

See [scripts/bench/README.md § Honest limits](../scripts/bench/README.md#honest-limits). Short version:

- Calibration-only; mainnet numbers would add confounds the harness cannot control for.
- One operator (provider 56). A different operator with a different number of data sets and a different wallet balance will see different absolute numbers.
- One window per backend. Day-to-day calibration variability is real; see the per-hour breakdown in `proverate.json` for intra-window noise.
- We swap the backend by stopping one and starting the other on the same host, sharing the Yugabyte database and PDP data set state. A production operator typically runs one backend at a time anyway, so this is the operator-realistic shape, but a cold cache on the just-started backend is visible in the first few minutes (handled by curioburst `-warmup 3`).
- Forest is retired from the public framing for this milestone. The report is Lotus-first because that is the actual comparison the product story needs.
- The current workspace snapshot only contains the completed Lantern run. The Lotus side still needs a captured run dir before this can be published as a fully populated comparison.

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
- Public publish step waits on the missing Lotus capture unless Nicklas decides to publish the Lantern-only draft first.
