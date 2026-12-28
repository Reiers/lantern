# Known issues

What we already know is wrong or incomplete, as of **v1.10.2**.

If you are testing Lantern and hit something on this page, you do not need to
report it. Everything else, we want to hear about. Report at
<https://golantern.io/test/>.

## Gas estimation

### Successful estimates return a conservative heuristic, not a metered number

**Issue:** [#183](https://github.com/Reiers/lantern/issues/183)

Lantern's local EVM does not meter gas. When a call executes successfully,
`eth_estimateGas` returns a fixed high value in the ~1.44 billion range rather
than the real cost. On the same call Lotus returns an actual measurement:

```
eth_estimateGas PDPVerifier.VERSION()
  Lantern   0x55b11017   (~1,437,900,823)
  Lotus     0x00b8d445   (~12,112,453)
```

**What this means for an operator.** Reverts *are* detected correctly, which is
the part that stops Curio broadcasting doomed transactions. A successful
estimate is safe but far too high, so anything that sizes a gas limit from the
estimate will over-reserve. Curio applies its own ceilings, so in practice PDP
work is unaffected, but a tool that trusts the number literally will look wrong.

**Status:** open. Real metering is a substantial piece of work on the local EVM
and is deliberately not in v1.10.2.

### call_actor modelling is limited to plain value sends

**Issue:** [#199](https://github.com/Reiers/lantern/issues/199)

PDP contracts move value through the FEVM native `call_actor` and
`call_actor_id` precompiles: `PDPVerifier.provePossession` burns its proof fee,
`FilecoinPay.settleRail` pays its payees. Both happen *before* the code that
actually reverts, so until v1.10.2 execution faulted at the burn, estimation
fell back to the heuristic, and Curio broadcast transactions that reverted on
chain and burned gas.

v1.10.2 models that path, but **only** for a plain value send: `METHOD_SEND`, no
flags, no parameter payload, to an account-type or EVM actor whose address
resolves without a state lookup (an ID address or an `f410` address), with the
value covered by the sender's balance.

Anything outside that still refuses to execute locally and falls back to the
heuristic exactly as before:

- a real actor method rather than a bare send
- the read-only flag set
- a CBOR parameter payload
- an `f1`, `f2` or `f3` target, which needs an init-actor lookup
- a native-actor target
- a value the sender cannot cover

This is deliberate. Guessing at a shape we have not modelled would produce a
confidently wrong estimate, which is worse than a fallback.

### Other gas and mpool gaps

- [#147](https://github.com/Reiers/lantern/issues/147): gas limits are not
  informed by prior receipts.
- [#146](https://github.com/Reiers/lantern/issues/146): `MpoolPushMessage` is not
  yet at full Lotus parity (`MsgUuid` deduplication).

## Security

### GO-2024-3218: no upstream fix available

**CVE-2023-26248 / GHSA-mqr9-hjr8-2m9w**, content censorship in IPFS via Kademlia
DHT abuse, in `github.com/libp2p/go-libp2p-kad-dht`.

v1.10.2 raises every other dependency with a known vulnerability to a fixed
version. This one has **no fixed version upstream**, so it is an accepted risk
and is allowlisted in the CI vulnerability gate.

**Why we judge it tolerable here.** The attack lets a hostile DHT population
suppress *discovery* of content. Lantern does not trust the DHT for consensus:
the bootstrap quorum requires a configured set of distinct operators, the daemon
refuses to start without the anchor written by `lantern init`, and head advances
require corroboration from multiple distinct peers. A censoring DHT can make
peer discovery worse. It cannot feed Lantern a false chain.

The allowlist entry is removed as soon as upstream ships a fix.

## Scope

Lantern is a light node for the PDP path. These are tracked but not implemented,
and are not expected to work:

- [#11](https://github.com/Reiers/lantern/issues/11) Curio Core umbrella
- [#87](https://github.com/Reiers/lantern/issues/87),
  [#90](https://github.com/Reiers/lantern/issues/90),
  [#91](https://github.com/Reiers/lantern/issues/91),
  [#92](https://github.com/Reiers/lantern/issues/92) full-node tier
- [#94](https://github.com/Reiers/lantern/issues/94) PDP/mid tier live soak
- [#99](https://github.com/Reiers/lantern/issues/99) `/rpc/v2` tipset selectors
- [#76](https://github.com/Reiers/lantern/issues/76) bridge-off parity tracking
- [#23](https://github.com/Reiers/lantern/issues/23) macOS `.app` notarization

## Fixed in v1.10.2

- [#182](https://github.com/Reiers/lantern/issues/182) `eth_getLogs` reported a
  log's `transactionHash` as the Filecoin message CID, so the hash could not be
  fed back into `eth_getTransactionByHash`. `transactionIndex` was also always
  `0x0`.
- [#199](https://github.com/Reiers/lantern/issues/199) estimation now survives
  the `call_actor` burn and pay path, within the limits above.
- [#202](https://github.com/Reiers/lantern/issues/202) full dependency security
  update, and release binaries are no longer built with a stale Go.
