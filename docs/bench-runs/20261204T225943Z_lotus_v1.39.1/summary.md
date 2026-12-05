# paired-run summary: lotus

- started: 2026-12-04T22:59:43Z
- duration: 2h
- lantern tag: unknown (unknown)
- host: macpro-node2 (Intel(R) Xeon(R) CPU E5-2667 v2 @ 3.30GHz)

## chain read burst
| method | n | err% | p50 ms | p99 ms | max ms |
|---|---:|---:|---:|---:|---:|
| `Filecoin.StateGetRandomnessDigestFromBeacon` | 235 | 0.00 | 8.1 | 39.8 | 80.3 |
| `eth_blockNumber` | 235 | 0.00 | 22.8 | 83.6 | 95.1 |
| `eth_call getChallengeRange` | 7050 | 0.00 | 65.6 | 108.7 | 221.3 |
| `eth_call getDataSetLeafCount` | 7050 | 0.00 | 65.4 | 111.7 | 221.1 |
| `eth_call getNextChallengeEpoch` | 7050 | 0.00 | 65.5 | 110.7 | 220.3 |
| `eth_getBlockByNumber latest` | 235 | 0.00 | 33.6 | 85.5 | 104.0 |
| `eth_getTransactionReceipt` | 1880 | 0.00 | 36.8 | 92.7 | 180.2 |

**head age (wall-clock):** node p50 17.9s, p95 27.9s, max 57.9s; slow samples (>=45s): 6

**correctness:** 0 view mismatches vs reference

## prove outcomes
- sent: 64
- confirmed: 45
- reverted: 0
- unbroadcast: 0
- pending: 19

## footprint
