# paired-run summary: lantern

- started: 2026-12-03T21:47:32Z
- duration: 4h
- lantern tag: unknown (unknown)
- host: macpro-node2 (Intel(R) Xeon(R) CPU E5-2667 v2 @ 3.30GHz)

## chain read burst
| method | n | err% | p50 ms | p99 ms | max ms |
|---|---:|---:|---:|---:|---:|
| `Filecoin.StateGetRandomnessDigestFromBeacon` | 474 | 0.63 | 1.4 | 7.3 | 15.4 |
| `eth_blockNumber` | 474 | 0.00 | 9.9 | 18.9 | 26.9 |
| `eth_call getChallengeRange` | 14220 | 0.00 | 10.8 | 508.5 | 969.7 |
| `eth_call getDataSetLeafCount` | 14220 | 0.00 | 10.8 | 508.1 | 971.2 |
| `eth_call getNextChallengeEpoch` | 14220 | 0.00 | 10.8 | 508.0 | 972.1 |
| `eth_getBlockByNumber latest` | 474 | 0.00 | 16.1 | 562.6 | 969.2 |
| `eth_getTransactionReceipt` | 3792 | 0.00 | 11.4 | 22.7 | 49.7 |

**head age (wall-clock):** node p50 16.0s, p95 26.0s, max 56.1s; slow samples (>=45s): 9

**correctness:** 0 view mismatches vs reference

## prove outcomes
- sent: 201
- confirmed: 97
- reverted: 60
- unbroadcast: 0
- pending: 44

revert causes:
- confirmed: 60

## footprint
- RSS p50 4.25 GB, p95 4.87 GB, peak 5.16 GB
- CPU p50 7.5%, p95 168.3%, peak 210.8%
- disk grew +0.00 GB over window (0.00 -> 0.00)
