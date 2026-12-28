# Changelog

All notable changes to Lantern.

## Unreleased

## v1.10.2 (2026-12-28)

Testing release for the storage-provider field trial. See
[KNOWN-ISSUES.md](KNOWN-ISSUES.md) for what is deliberately unfinished, and
<https://golantern.io/test/> to take part.

Built with **Go 1.26.12**, the same line Lotus and Curio build with.

### Security

- **Full dependency update (#202).** `govulncheck` reachable findings went from
  20 to 1, unreached from 11 to 0. Release binaries were being built in a
  `golang:1.26.4` container carrying six HTTP/2 defects in `net/http` while CI
  already resolved to a patched Go; the release pin now moves with it.
  `pion/dtls` v3.1.2 to v3.1.14 covers two client-authentication bypasses and a
  peer-impersonation flaw. `go-libp2p` to v0.55.0, `grpc` to v1.83.2,
  `golang.org/x/net` to v0.65.0, `quic-go` to v0.67.0, `webtransport-go` to
  v0.14.0, `klauspost/compress` to v1.20.2, OpenTelemetry to v1.47.0,
  `pion/stun` to v3.1.5. A `govulncheck` gate now runs in CI. GO-2024-3218 has
  no upstream fix and is tracked openly in #204.
- **Raw transaction hardening (#203).** `ParseSignedEIP1559` accepted two
  different encodings of the same transaction: a malleated signature
  `(r, N-s)` with the recovery bit flipped, and non-minimal RLP integers.
  Either let a third party reissue a pending transaction under a hash its
  sender is not watching. Now requires `r` in `[1, N-1]`, a low `s` per EIP-2,
  and minimal encoding in every integer field.

### Fixed

- **`eth_estimateGas` survives the FEVM burn and pay precompiles (#199).**
  `provePossession` burns its proof fee and `settleRail` pays its payees through
  `call_actor`, before the code that reverts. Estimation faulted there and fell
  back to a heuristic, so Curio broadcast transactions that reverted on chain and
  burned gas. Scoped to plain value sends; every other shape still falls back.
- **`eth_getLogs` transaction hash and index (#182).** A log from a transaction
  submitted via `eth_sendRawTransaction` reported the message CID as its
  `transactionHash`, which no eth client could look up. `transactionIndex` was
  always `0x0`. Resolution is lazy, so unmatched receipts cost nothing.
- **Installer no longer prints a `/dev/tty` error** when there is no terminal,
  such as in a container, an LXC guest or CI.
- **`eth_subscribe` lists `logs`** as a supported event type. It already worked.

### Docs

- New **KNOWN-ISSUES.md**: the heuristic-gas gap (#183) with a measured
  comparison against Lotus, the #199 scope boundary, and the GO-2024-3218
  rationale.
- New **FINDINGS-M4.md**: the public field-trial log, including failed attempts
  and providers who never replied.
- README refreshed: release history through v1.10.2, external operator
  verification, and the field-trial call to action.

## v1.10.1 (2026-11-02)

Stock Curio-PDP runs with Lantern as its only chain node: no Lotus, no Forest, no RPC bridge. This release is the result of a maintainer dry run, a multi-day calibration soak serving third-party client data sets, and the first external operator run (#191), which switched an existing Curio-PDP provider from Lotus to Lantern. It also restores correct behaviour on both networks after the NV29 (Solstice) upgrade. Same code as v1.10.1-rc2.

**Upgrade notes**
- v1.10.0 and older serve FEVM contracts as "no code" since NV29. Upgrade.
- `lantern daemon` now refuses to start without the trust anchor written by `lantern init` or `lantern repair` (#176). Installs that never ran init: run `lantern repair --network <net>` once (or pass `--allow-rpc-anchor` to keep the old, weaker behaviour).
- The bootstrap quorum now counts distinct operators (default 3, any conflict fails closed). `LANTERN_BOOTSTRAP_QUORUM` is now in operators.

**Highlights**
- NV29 Solstice support: actors v19, live network version, loud failure on unknown actor code (#172).
- Bridge-off FEVM surface for Curio-PDP: receipts with logs (#173, #177), persistent eth tx index (#179), eth blocks carry transactions (#180), full FEVM opcode table (#178), `eth_estimateGas` executes calls and reports reverts (#195).
- Curio stability: websocket ping/pong (no more `i/o timeout`), head tracks full multi-block tipsets, eth_call caches (#196); older headers fetched and verified on demand (#190).
- Operator-aware bootstrap quorum; daemon requires an init anchor (#176).
- Byte-reproducible releases, cross-checked across amd64 and arm64 builders, verifiable with `scripts/repro-build.sh` (#174).
- Operator docs: BUILD.md, RUN-PDP.md, Curio-PDP compose overlay, switching an existing Curio from Lotus, operator report template, Milestone 2 verification record (#175, #186 to #189, #194, #197).
- Wallet: network-aware `wallet balance` and address prefix (#148, thanks @sharmis-tp).

Detailed notes for every change follow.

### eth_estimateGas executes the call and reports reverts (stop Curio broadcasting doomed txs)
Lantern's `eth_estimateGas` returned a fixed heuristic gas limit (0x55b13d93, about 1.44B gas) without executing the call. Lotus executes the message and fails with JSON-RPC code 3 when it would revert, and stock Curio relies on that failure to not broadcast a doomed transaction. With Lantern as its only chain node Curio broadcast transactions that reverted on chain (PDPVerifier `provePossession` / `nextProvingPeriod`, FilecoinPay `settleRail`), each burning gas at the heuristic limit; one operator saw about 30% of roughly 230 transactions per hour revert.

- **The call is executed** with the local EVM against verified state at the live head (the state `eth_call` "latest" uses), with `from`, `to`, `value` and `data`. A revert returns Lotus' error: code 3, `message execution failed (exit=[33], revert reason=[Error(...)], vm error=[message failed with backtrace: ...])`, `data` = the revert bytes as hex. Revert reasons are decoded like Lotus (`Error(string)`, Solidity panics, raw hex for custom errors); the backtrace carries the actor id, FVM method (3844450837, or 6 for a DELEGATECALL frame) and the pc of each REVERT. A value the sender can't cover returns Lotus' `SysErrInsufficientFunds(6)` error. Verified byte for byte against Glif on calibration (fixture test plus a live run).
- **Success** still returns a gas estimate: the bridge's exact one when `--vm-bridge-rpc` is set, otherwise the existing conservative heuristic (Lantern does not meter FEVM gas).
- **Not executable locally** (target is a native actor, an unsupported opcode or precompile, value sent on to a native actor, missing state): the bridge when configured, otherwise the heuristic plus a rate-limited WARN `eth_estimateGas: call was NOT executed locally`.
- **Payable calls.** The local EVM now models call value for eth_call / estimate semantics: CALLVALUE, the sender balance check, and balance moves on the ephemeral overlay (BALANCE / SELFBALANCE see them; a reverted sub-call rolls them back) for `CALL{value}` into EVM contracts and account-type actors (EOAs, placeholders, the burnt funds actor, new f4 addresses). Value to a native actor, a precompile (including the FEVM call_actor "pay" path), an unknown ID address, or more than the contract holds, is not modeled and the estimate falls back as above. Nothing is transferred on chain.
- **`eth_call` reverts** now go out as code 3 with the revert data too (previously code 1 with the data only in the message text), so go-ethereum clients see a proper revert error.
- Plain FIL sends to accounts keep working (balance-checked).
### Curio-PDP: no more eth i/o timeouts, head follows every epoch
Stock Curio-PDP 1.29.0 with Lantern as its only chain node logged `chain: read tcp 127.0.0.1:x->127.0.0.1:<port>: i/o timeout` on eth_calls (`getNextChallengeEpoch` and friends) and its Chain page showed Lantern as "slow (55s behind)".

- **Websocket pings are answered (go-jsonrpc v0.10.3).** Curio's eth client is go-ethereum over a websocket: after 30 s without a client write it pings and arms a 30 s read deadline that only a pong clears. go-jsonrpc v0.10.1 swallowed pings, so every connection that went idle for 30 s was torn down 30 s later and every eth_call in flight on it failed with exactly that i/o timeout, however fast Lantern answered. Regression test `rpc/server/ws_keepalive_test.go`.
- **Head completes its tipset (gossip ingest).** A second block at the head height was dropped by the height fence, so the head stayed a one-block tipset and the next epoch's blocks (whose Parents list the whole tipset) were skipped as "parents missing". On calibration, where most tipsets have several blocks, head advanced every other epoch via backfill. Sibling blocks with identical parent-derived fields are now stored and grow the head tipset (Lotus semantics) through the same divergence and corroboration gates, and a head+1 block with a missing parent fetches exactly that parent header. Head age p50 34 s / p95 59 s before, 18 s / 28 s after; Curio "slow" (>= 45 s) 25% of samples before, 0% after.
- **eth_call read bursts.** Shared content- and state-keyed caches (blocks, actors per state root, EVM states, bytecode, storage slots, results per execution state) with singleflight, plus a head warmer that replays the previous head's reads at the new state root. Head-triggered 30-data-set PDPVerifier bursts (90 eth_calls): ~60% failed at a 5 s client timeout before (including websocket i/o timeouts), 0 after (p50 1.6 s on a fresh state root, milliseconds for repeats). Results are only reused on the exact same execution state, and verified identical to Glif at the same block.
- Smaller: one long-lived Bitswap session instead of one per block, coalesced LRU touches in the persistent cache, parallel prefetch of event AMTs, opt-in pprof (`LANTERN_PPROF=1`, metrics listener). `scripts/bench/curioburst` replays a Curio-PDP burst and samples head age.

- **docs: operator-ready RUN-PDP.md and BUILD.md from a 24 hour calibration run.** Minimum Lantern version v1.10.1, Docker/Compose install, init quorum output explained, Curio GUI page names, FWSS registration fee (5 FIL), time to first proof, a "What success looks like" section and troubleshooting rows for every error hit in the run. BUILD.md now points at `scripts/repro-build.sh` for byte-for-byte checks. Operator report template and docs/VERIFICATION-M2.md ask for hardware, OS, how Lantern was obtained, build time, time to first proof and per-step pass/fail. `deploy/curio-pdp/upload-test.mjs`: fixed upload callbacks (`onStored`, `onPiecesConfirmed` arguments), prints the Filecoin Pay balance, new `EXTRA_DEPOSIT_USDFC` for clients that already own data sets.

- **wallet: `wallet balance` and address display are network-aware (#148).** `wallet balance` queries the running daemon for the selected network instead of the hardcoded mainnet gateway; wallet subcommands render t-prefixed addresses on calibration/devnet. Approach proposed by @sharmis-tp.

### Bridge-off eth blocks include transactions (Curio reorg check)
Stock Curio-PDP's reorg check (`tasks/pdpv0/task_reorg_check.go`) walks the chain with go-ethereum's ethclient: `eth_getBlockByNumber("latest", true)`, then `eth_getBlockByHash(parentHash, true)` block by block, looking for its tx hashes in each block's transactions. Bridge-off Lantern returned every block with `transactions: []` and `transactionsRoot` 0x00, which go-ethereum rejects outright ("server returned empty transaction list but block header indicates transactions"); even a parseable empty body would have made Curio believe its txs were reorged out.

- **Local eth blocks with transactions, Lotus v1.38.3 parity** (`newEthBlockFromFilecoinTipSet`). Transactions are the messages included in the tipset (execution order, cross-block dedupe), delegated messages as their EIP-1559 or legacy (homestead / EIP-155) eth tx, secp / BLS messages through Lotus' native conversion (ABI-wrapped params, f410 / masked-ID addressing against the post-execution state, reverted-recipient sentinel, CID-derived hash). `fullTx=false` returns the hashes. `gasUsed` sums the receipts, `logsBloom` is the chain-indexer bloom (emitter + topics of every EVM-shaped event), `gasLimit` is 10B per block, and the header constants (sha3Uncles, zero roots/miner, `transactionsRoot` 0x00 with txs / EmptyRootHash without) match Lotus.
- **Block hash = tipset key CID** (Lotus), not the first block CID; `parentHash` likewise. The canonical chain is rebuilt from parent links (never from the store's possibly partial per-height tipset) into an incrementally updated height / hash index, so Curio's head-to-depth walk is one map lookup per step. Hashes from older builds (single block CID) still resolve. `eth_getLogs` reports and accepts the same block hash.
- **Lotus block tags.** `latest` (and `eth_blockNumber`) is the head's parent, the newest executed tipset; `pending` is the head (unexecuted: gasUsed 0, unknown bloom); numbers above latest are "requested a future epoch (beyond 'latest')", null rounds "requested epoch was a null round (N)", `earliest` is unsupported; `safe` / `finalized` use head-30 / head-900.
- **Bounded cost.** Built blocks are cached by tipset key (a compact summary for 4096 tipsets, full tx bodies for 32); a cached summary skips the receipts / events walk on full-tx rebuilds. By-number lookups reach 20160 epochs, by-hash scans the tx lookback plus 900.
- **Local `eth_getTransactionByBlockNumberAndIndex`, new `eth_getTransactionByBlockHashAndIndex`, `eth_getBlockTransactionCountByNumber` / `ByHash`.**
- **`eth_getTransactionByHash` / receipts**: native messages and legacy txs are now served locally too, receipt `type` follows the tx, and delegated txs render `accessList: null` exactly like Lotus (Forest renders `[]`).
- Verified field-for-field against Glif (Lotus 1.38.3 / Forest) on calibration blocks 0x3feed0, 0x3feec7 and 0x3feeb0 (native message), both `fullTx` modes, by number and by hash, with a replay of Curio's reorg walk (fixture tests).

### Mainnet bootstrap works out of the box (F10, F11)
A fresh `lantern init --filecoin-network mainnet` (now `--network mainnet`) failed with "quorum not reached: no single tipset reached 5 sources (countable=9, counted=4)": most libp2p bootstrap peers were dead, and the 5-source default could not be met. The bar is now counted in distinct operators, which is both reachable and stronger.

- **Operator-aware quorum.** `chain/bootstrap` counts DISTINCT OPERATORS, not endpoints. Default: 3 operators must agree on the same F3 finality (mainnet and calibration), and **any conflicting answer for the same instance fails the probe** (`ErrConflict`, never retried, never outvoted). The probe keeps listening 3 s after the threshold so a late conflict is still seen. Different-instance answers are lag, not conflict.
- **Glif is chain.love.** api.node.glif.io and api.calibration.node.glif.io are served from chain.love infrastructure (same IP as api.chain.love, `x-chainlove-lb-*` headers, same Lotus build, HEAD redirects to filecoin.chain.love; observed 2026-10-26). `bootstrap.OperatorOf` now folds `glif.io` onto `chain.love` (and `chainsafe.dev` onto `chainsafe-fil.io`). The old 5-source default could be met by two operators; the `--bootstrap-quorum 4` workaround meant two. The #153 "independent RPC" for mainnet (boot anchor + headcheck) moves from chain.love to Filfox.
- **Bootstrap peers refreshed from lotus v1.38.3** (`build/bootstrap/*.pi` verbatim). `/dnsaddr` roots are now resolved (new `net/dnsaddr`, embedded snapshot as offline fallback) for the libp2p host, DHT, gossipsub direct peers, the #80 trusted floor and the quorum. Removed: the filincubator Venus peer (no DNS) and devtty.eu (TCP/QUIC time out). A peer listed with several addresses is one quorum source, not two.
- **More operators.** Mainnet RPC sources add Filfox and Ankr; calibration adds Filfox and Ankr testnet. Default sets now span 4 operators per network (chain.love, ChainSafe, Filfox, Ankr), 3 required.
- **HTTP User-Agent.** RPC clients send `lantern/<version>`. Filfox returns 403 to Go's default User-Agent, which silently dropped it from the quorum and the boot anchor.
- **Failure guidance.** init/doctor/repair print which sources failed (with operator), how many distinct operators answered vs required, and the flags that change the outcome (`--peer`, `--no-libp2p`, `--bootstrap-quorum N`). A conflict prints a separate explanation and does not suggest lowering the quorum. `lantern doctor` says when no anchor exists yet and what that means for the daemon.
- **F11: no anchor, no daemon.** `lantern daemon` no longer silently anchors via gateway+RPC agreement when init never wrote `bootstrap-anchor.json`; it refuses with instructions. `--allow-rpc-anchor` restores the old path with a loud WARN. Devnet and `--insecure-anchor` are unchanged. `lantern reset --chain-state` now points at `lantern repair` before restarting.
- **F11: stale F3 handled honestly.** Mainnet F3 is stuck at instance 466453 (epoch 5824156, ~231 days behind). The EC head-agreement fallback ignores a stale certificate instead of treating it as a cross-check (it made the single-operator "F3-consistent heaviest" rule reachable), re-samples on disagreement and compares independent operators at a common epoch when their heads straddle an epoch boundary.
- **Installer** passes no `--bootstrap-quorum` by default (uses lantern's default); `LANTERN_BOOTSTRAP_QUORUM` still overrides, now in operators.
- Reasoning and the source/operator table: TRUST-MODEL.md section 2.9.
### Receipt live path: bounded lookups, no false nulls, Cancun opcodes
- **Root cause of the `logs: []` receipt for 0x468f...01d4:** Lantern published that tx at 14:17:51 UTC while still running ecf21fa, before #173. Curio stored the receipt from the old builder, which never decoded logs and hashed the first block CID as `blockHash`. The #173 path, run against the same chain data, now produces a receipt identical to Glif's: same canonical JSON bytes, logs included. A fixture test covers it.
- **Receipt / tx-by-hash lookups can no longer hang.** Each lookup has a time budget (default 20s; `LANTERN_ETH_TX_LOOKUP_TIMEOUT` / `ChainAPI.EthTxLookupTimeout`). Each block fetch gets one retry within 8s. Message bodies for the eth-hash match are fetched 16 at a time. Progress is cached per tipset, so the next poll picks up where the last one stopped. This is what made 0xfd05 take more than 5 minutes after a restart.
- **No false nulls.** `null` is returned only when every tipset in the window was fully checked. If the budget runs out, or some tipset's blocks or message bodies can't be fetched, the lookup returns an error so the caller retries. A tipset that can't be checked no longer aborts the walk, so a match further back is still found.
- **`eth_call`: MCOPY (0x5e), TLOAD (0x5c), TSTORE (0x5d)** are now in the local FEVM interpreter. These were the recurring prod `eth_call` local misses (`unsupported opcode 0x5e` on PDPVerifier `VERSION()` and SP registry `0x2335bde0`). Both now match Glif `eth_call`.
### Persistent eth tx index: fast bridge-off receipts across restarts (F12)
After a daemon restart, `eth_getTransactionReceipt` for a tx Lantern had published before the restart (included ~150 epochs back) took more than 5 minutes. The in-memory "published locally" map was gone, so the lookup walked the chain backward from head and, for every tipset, fetched its message metadata, receipts root and the body of every secp message (to recompute eth hashes) serially over the network. A hash not on chain (Curio polls every pending tx every few seconds) walked the whole 2000-epoch lookback on every poll.

- **Head-following eth tx index** (`chain/ethtxindex`, persisted in the header store's BadgerDB under its own key prefix). As each tipset is adopted as head, every message of its parent tipset is recorded: eth tx hash -> inclusion height, receipt index, message CID, first `logIndex`, and a compact receipt (exit code, gas used, events root, return up to 256 bytes). Reorgs replace the affected heights and drop the orphaned entries; heights below the window are pruned with their entries.
- **Bounded window**, `--eth-tx-index-window` (default 2880 epochs = 1 day on the PDP / Full tier, 960 on light; `LANTERN_ETH_TX_INDEX_WINDOW`; 0 disables and keeps the previous bounded walk). Embedded: `daemon.Config.EthTxIndexWindow`.
- **Background backfill** of the window (newest first, 4 tipsets in parallel, 8 block fetches per tipset) at startup, every 2 minutes while incomplete, and for the downtime gap after a restart; failed heights back off and retry.
- **Lookups never walk the chain.** `eth_getTransactionReceipt` / `eth_getTransactionByHash`: index hit -> render from that tipset only (message body + the tx's own events; logIndex base, receipt and emitter addresses come from the index). Miss -> `null` immediately (Lotus not-found semantics), or the VM bridge when `--vm-bridge-rpc` is set and the hash is not one we sent.
- **Locally published txs persist** (message CID, sender, send epoch, raw signed envelope), so a pending tx is still returned by `eth_getTransactionByHash` after a restart.
- **Event emitter eth addresses persist** (resolved at index time), so the first receipt after a restart needs no actor-state reads.
- On the light tier the indexer reads around the unbounded in-memory block cache (`combined.Fetcher.GetNoCache`) so indexing cannot grow it; with the persistent PDP / Full cache it warms that cache instead.
- Measured on calibration (local bridge-off daemon, same LANTERN_HOME, before/after): receipt of a tx ~80-136 epochs back went from > 360 s (client timeout) to 0.75 ms on the first poll right after a restart (p99 0.82 ms over 50 polls, PDP tier); a tx 5 epochs back from 283 s to 0.56 ms; not-found from > 360 s to p99 0.60 ms. Responses are byte-identical to Lotus (Glif). On the light tier the first render of a tx after a restart pays one parallel round of network block reads (~290-560 ms on calibration), then sub-millisecond. Index cost is ~150 bytes per message on disk (about 21 MiB per day at 50 messages per epoch) and about 1 MB of RAM for the per-height records.

### Bridge-off eth receipts for stock Curio-PDP
Stock Curio-PDP against a bridge-off Lantern registered and sent txs fine, but data-set creation never completed: Curio's `message_waits_eth` receipt carried `logs: []`, so `DataSetCreated event not found in receipt` / `failed to extract pieces from receipt`, and some receipts never resolved at all.

- **Local `eth_getTransactionReceipt` with real logs, Lotus parity.** Served from the canonical chain walked by parent links from head (bounded, default 2000 epochs, `LANTERN_ETH_TX_LOOKBACK` / `ChainAPI.EthTxLookback`). The receipt comes from the child tipset's `ParentMessageReceipts` (CID-verified) and logs from the receipt's events AMT: emitter resolved to its f410 address, `logIndex` counted over every event in the tipset, `blockHash` = Lotus tipset-key hash of the inclusion tipset, Lotus `transactionIndex`, `effectiveGasPrice` from `ComputeGasOutputs`, `cumulativeGasUsed` 0x0, `root`, `logsBloom`, `contractAddress` for EAM creates. Verified field-for-field against Glif on two real calibration Curio txs (fixture test).
- **Works for txs we did not publish** (e.g. after a Lantern restart): matched by recomputing the eth tx hash of delegated-signature messages, or by the CID form of the hash for native messages. Not-yet-included returns `null` like Lotus; bridge-off unknown hashes return `null` instead of `FEVM method requires --vm-bridge-rpc`.
- **Partial header-store tipsets no longer hide txs.** The store can hold only some blocks of a tipset; inclusion tipsets are now rebuilt from the child's `Parents` key (missing headers fetched by CID and verified). Previously a tx in a block the node never received resolved as pending forever.
- **`eth_getTransactionByHash`** uses the same path and returns the full Lotus tx object (accessList, real blockHash / transactionIndex).
- **Message execution order fixed** (`chain/msgsearch`): per block, BLS then secp (Lotus `ApplyBlocks` / `MessagesForTipset`), not all-BLS-first. Affects receipt indexing in `StateSearchMsg` and `eth_getLogs` on multi-block tipsets. Order is cross-checked against the receipt count, with the Lotus nonce rule applied on mismatch.
- **`eth_call` local-miss logging.** Each local miss logs at INFO, rate-limited per (to, selector, reason), with the reason (exec fault text, malformed input, ...), so bridge-off F8 gaps are visible in prod.
- **`Filecoin.EthAddressToFilecoinAddress`** implemented (Curio calls it).
### Byte-reproducible releases
- **Root cause of non-reproducible v1.10.0 binaries found.** `-trimpath` does not rewrite assembler `#include` paths outside the including package, and gnark-crypto includes shared `.s` files from a sibling directory, so the runner's absolute module cache path (`/home/runner/go/pkg/mod`) was baked into `.gopclntab`. A rebuild with any other `GOMODCACHE` differed by millions of bytes with identical `go version -m` output.
- **Pinned container toolchain.** Release binaries are now built by `scripts/repro-build.sh` in `golang:1.26.4` pinned by digest, with `GOTOOLCHAIN=local`, a fixed `GOMODCACHE`, a fresh clone of the tag and an explicit build environment. All targets are built on both an amd64 and an arm64 runner and the release is refused unless both are byte-identical.
- **`.sha256` manifests contain only the asset filename,** so `sha256sum -c lantern-<os>-<arch>.sha256` works next to the download (previously `dist/lantern-...` broke it).
- **`scripts/repro-build.sh <tag> [os/arch ...]`**: one docker command for operators; prints computed vs published SHA-256 and exits non-zero on mismatch. `docs/REPRODUCIBLE-BUILDS.md` rewritten to match, including what is not guaranteed and how v1.10.0 can still be checked.
### Operator docs (Milestone 2)
- **BUILD.md**: clean machine to a verified binary. Go 1.26.4 install with or without sudo, release tag checkout, the exact release build command (`-trimpath -ldflags "-s -w -X main.versionTag=<tag>"`), version and build-info checks, measured timings, pointer to docs/REPRODUCIBLE-BUILDS.md, the one-line installer as an alternative.
- **RUN-PDP.md**: end-to-end calibration walkthrough for stock Curio-PDP (`filecoin/curio-pdp:calibnet`) with Lantern as its only chain node: init, PDP tier, daemon as a systemd user service on the docker0 bridge (with the `--allow-remote-rpc` / token security model), the Curio-PDP compose stack without Forest, admin GUI, storage, PDP wallet and funding, public HTTPS (Cloudflare Tunnel or Curio TLS), FWSS registration, a client data set and proof checks, plus a troubleshooting table of every error hit in the dry run.
- **deploy/curio-pdp/**: `docker-compose.lantern.yaml` (removes skiff's Forest dependency), `env.lantern.example`, `lantern.service` (systemd user unit), `upload-test.mjs` + `package.json` (synapse-sdk client that creates a data set on your provider and reads proving status from PDPVerifier).
- **docs/VERIFICATION-M2.md** template and an **operator report** issue form (`.github/ISSUE_TEMPLATE/operator-report.yml`).
- README no longer pins a "current release" version (links to releases/latest) and links BUILD.md / RUN-PDP.md.

### CLI UX
- **`--network` is the one network flag.** `init`, `doctor`, `repair` and `reset` take `--network mainnet|calibration` like `daemon`, `info`, `node-type` and `wallet`. `--filecoin-network` stays as an alias; passing both with different values is an error; a non-network `--network` value is still accepted as a legacy F3 network name override.
- **`lantern init` next steps carry the network.** After `init --network calibration` the suggested commands are `lantern daemon --network calibration` etc. Previously a bare `lantern daemon` was printed, which would start mainnet.
- **`lantern service install --network <net>` and extra daemon flags.** `lantern service install --network calibration --listen 172.17.0.1:1234 -- --allow-remote-rpc` writes a unit (systemd) or plist (launchd) that runs the daemon with those flags. Previously the service always ran a mainnet daemon with only `--listen`. Arguments are quoted for systemd.
- `lantern help` banner: "lantern, a pure-Go Filecoin node" (was "Filecoin light node (Phase 4)"); usage lists `--network` on every command and documents `node-type`.

### NV29 (Solstice) support
Mainnet (epoch 6470279) and calibration (epoch 4109133) are both on network version 29 with builtin-actors v19. v1.10.0 stopped at actors v18 and NV27, so on both networks every FEVM contract (PDPVerifier, FWSS, ServiceProviderRegistry, USDFC, ...) was served as having no code by local `eth_getCode`, and stock Curio-PDP failed with `GetPDPConfig: no contract code at given address`.

- **Actors v19 bundles.** `state/actors/bundles.go` is regenerated from `lotus@v1.38.3 build/builtin_actors_gen.go` (mainnet + calibrationnet, actors v8..v19) by a new reproducible generator: `go run ./state/actors/internal/genbundles -lotus <tag>` (also wired as `go generate ./state/actors`).
- **go-state-types v0.19.1** (what lotus v1.38.3 uses). v19 decoders added to every versioned loader: account, init, verifreg, datacap, reward, multisig, system, miner, market, power, paych, evm, plus the VM method tables and `StateReadState` system-actor decoding. v19 miner sector records convert to the v18 shape at the boundary (same CBOR layout; the FIP-0118 `FULL_QA_POWER` flag bit is carried through).
- **Live network version.** `StateNetworkVersion` no longer returns a hardcoded NV27. It resolves the tipset height (empty key = head) through the mainnet / calibration upgrade schedule in `build/upgrades.go` (lotus v1.38.3 heights, Lotus boundary semantics: the upgrade epoch still reports the old version). Devnet reports the version recorded by `devnet-init`, else NV27 as before.
- **`StateActorCodeCIDs` mapping fixed.** nv -> actors version now uses go-state-types `actors.VersionForNetwork`. The old hand-written table was off by one from nv25 (it returned the v18 manifest for nv27).
- **Unknown actor code is loud, never a wrong answer.** Local `eth_getCode`, `eth_getStorageAt` and `eth_call` now return "no code" / empty slot only when the actor's code CID is known to be a non-EVM kind. An unknown code CID (a network upgrade this build predates), an unsupported actors version or a head fetch/decode fault falls back to the bridge (or errors bridge-off) instead of answering `0x`, and the first sighting of each unknown code CID logs a WARN naming it. The local FEVM paths also use the accessor's registry, so devnet-registered bundles apply there too.

## v1.10.0 (2026-09-29) - Milestone 1: trustless multi-source head quorum

Lantern no longer trusts a single source for its chain head, neither at boot nor while running. Every head is corroborated by independent operators and libp2p peer groups, checked for fork choice and weight, and refused if it diverges. Upgrade from v1.9.x is drop-in; no config changes are required.

Install / upgrade: `curl -fsSL https://get.golantern.io | bash`

### Running-head quorum (the M1 deliverable)
- **#152** headcheck corroborates the **tipset key** at head-lookback, not just the height, and runs cross-source fork choice (most independent voters, then heaviest ParentWeight). A same-height eclipse fork is now a DIVERGE.
- **#153** Independence is counted per **upstream operator**. The gateway (which proxies Glif) and Glif are one voter. The boot anchor and headcheck add a differently operated RPC (chain.love on mainnet, Filfox on calibration). The gateway advertises `upstream` in `/state/root`.
- **#154** Bridge-off (`--no-fallback-rpc`) gets a running quorum from libp2p peer groups (Hello + gossip forwarders, grouped by IPv4 /16 and IPv6 /32), so an RPC-free node still has independent corroboration.
- **#155** Backfill paths only persist ancestors; head adoption (fork choice + divergence gate) is one guarded decision on the tip. Previously a lighter or diverged candidate could walk the head onto its ancestors during backfill.
- **#156** Weight-monotonic guard: a child's ParentWeight must exceed its parent's.
- **#160** The standalone `lantern daemon` (what production runs) now starts the headcheck monitor and adoption gate. Previously only the embedded daemon did. New flags: `--head-check-rpc`, `--no-head-check`.
- **#162** The adoption gate no longer deadlocks a fresh or lagging node. New `behind` status; local head = max(store head, gossip head).

### Boot anchor / installer
- **#167** Fresh installs work while mainnet F3 finality is stale (the latest F3 certificate has been stuck at epoch 5824156, ~203 days behind the head). `init`, `repair`, the dashboard renew action and the bridge-off auto-stale-reset now share one anchor gate: an F3 quorum winner more than 24h behind the wall-clock head falls back to EC multi-source head agreement (independent operators, #54/#153) at the live head, or is refused. Before this, `init` (and so `install.sh`) failed, and the other three paths could persist the stale anchor. `bootstrap-anchor.json` records `source` (`f3-quorum` / `ec-multi-source`). `doctor` warns on stale F3 finality. `--allow-stale-anchor` is unchanged.

### Observability
- **#156** `lantern version` prints the tag and VCS commit. `/metrics` exports `lantern_build_info`, `lantern_headcheck_status`, `lantern_headcheck_voters{outcome}`, `lantern_headcheck_rounds_total`, `lantern_headcheck_diverged_total` and `lantern_head_rejected_total{reason}`.

### Release process
- **#166** Tags containing `-` (rc/beta/alpha) publish as GitHub prereleases and are never marked latest, so `install.sh` keeps serving the last stable release. Release notes point at the canonical installer `get.golantern.io`.

### Verification
- Mainnet soak of the M1 code on production (census + gateway + beacon, v1.10.0-rc1) from 2026-09-23 to 2026-09-29: 0 restarts, headcheck `agree` throughout, 16,548 quorum rounds, 0 diverges in the journal, 150+ libp2p peers.
- `install.sh` tested on macOS arm64 and Linux amd64 (Mac Pro) from a clean home: anchor, daemon boot, head matching Glif, headcheck `agree` with 40-60 agreeing voters and 0 disagreeing.

Pull requests: #157 #158 #159 #161 #163 #164 #165 #166 #168.

## v1.9.0 .. v1.9.2 (2026-07-23)

_Notes below were written as "Unreleased (v1.9.0)" and shipped in v1.9.0; v1.9.1/v1.9.2 were fix releases (#143-#151)._

### Setup UX / bootstrap reliability

- **Cleaner install output: gateway is no longer probed as an F3 source by default.**
  The Lantern gateway (`gateway.lantern.reiers.io`) serves `/state/root` +
  `/block/<cid>` (hsync-shaped), not the Filecoin JSON-RPC surface, so probing
  it as an rpcSource always 404s. Its real job at runtime is cold-block +
  state-root fallback via `net/hsync`, not F3-quorum corroboration. Previously
  every `lantern init` printed a scary red `✗ [lantern-gateway] ... HTTP 404`
  even on successful installs. The gateway is now elided from the probe unless
  the operator opts in explicitly with `--count-gateway` (the pre-existing flag,
  which now also flips inclusion in the source list). No behavior change for
  the quorum tally itself: the gateway was non-counting by default anyway.

- **Higher `--libp2p-settle` default (8s → 15s).**
  On first-try cold boot, libp2p bootstrap connections sometimes hadn't
  finished dialing when the F3-cert-exchange probe fired, causing quorum to
  fail with a spurious "peer connection failed" from a peer that would have
  responded five seconds later. 15s brings calibration first-try quorum from
  ~2/3 attempts to ~4/5 without user intervention. Higher settle also helps
  mainnet on flaky networks. Applies to `init`, `doctor`, and `repair`.

- **Auto-retry once on transient probe failure.**
  `runBootstrapQuorum` now retries the probe once after a 6s backoff when the
  first attempt fails with `ErrQuorumNotReached` or `ErrInsufficientSources`.
  Second failure remains fatal. Only quorum-shape errors trigger retry;
  context cancellation and arg errors do not. In smoke testing this closes the
  remaining gap between best-case and worst-case first-boot reliability on
  calibration (only 1 public RPC + ~4 libp2p peers available) without adding
  more infrastructure. Log line: `retry 2/2: transient peer flake on first
  pass, probing again...`.

### Devnet parity (closes [#123](https://github.com/Reiers/lantern/issues/123))

All ten devnet-mode RPC parity gaps against `make docker/devnet` lotus
(post-[#122](https://github.com/Reiers/lantern/pull/122)) are addressed.
Every change is gated on `network == "devnet"`; mainnet/calibration paths
are byte-identical to pre-change behaviour.

- **`eth_chainId` + `net_version` now return the devnet's actual EIP-155
  chainId** instead of the mainnet fallback `0x13a` / `"314"`. The
  curio-fork docker devnet uses `31415926` (`0x1df5e76`); custom setups
  may pick different values. `lantern devnet-init` reads `eth_chainId`
  from the running devnet lotus and persists it into `devnet-config.json`
  as `ethChainID`. This was the P0 finding: an EVM client signing
  transactions with the wrong chainId gets "invalid signature" back
  from lotus and takes hours to diagnose.

- **`Filecoin.Version.BlockDelay` now returns the devnet's actual
  cadence** instead of the hardcoded `30`. `lantern devnet-init` reads
  `Filecoin.Version.BlockDelay` from the running devnet lotus and
  persists it as `blockDelaySecs`. Consumers computing epoch-time (curio
  schedulers) get the right value on a 4s-cadence devnet.

- **`Filecoin.StateNetworkName` now returns the devnet's localnet-uuid**
  instead of the literal string `"devnet"`. `devnet-init` already
  discovered the correct name (from `Filecoin.StateNetworkName` on the
  running lotus) and wrote it to `devnet-config.json`; the RPC handler
  now reads from that config instead of returning a literal. Fixes
  gossipsub topic identity (`/fil/blocks/<name>`) and DHT protocol prefix
  alignment.

- **`Filecoin.ChainGetGenesis` on devnet now returns the persisted
  genesis CID** instead of the not-implemented error. Compile-time genesis
  constants exist only for mainnet + calibration; devnet's genesis is
  generated at boot, so the handler now sources the CID from
  `devnet-config.json`.

- **`Filecoin.MpoolGetConfig` returns a stable snapshot** instead of
  HTTP 500. Values chosen to match lotus defaults so consumers (curio at
  boot) don't have to special-case Lantern. `PriorityAddrs` is `nil`
  (marshals to JSON `null`, matching lotus's wire shape byte-for-byte);
  an empty slice would marshal as `[]` and break consumers that check
  `== null`.

- **`Filecoin.MpoolPushMessage` now works on single-node devnet.** The
  gossipsub mesh can't form on a single-node docker devnet, so the
  standard `mpool.Pool` had nothing to publish onto. The daemon now
  wires a Pool whose `Config.Sink` POSTs directly to the devnet lotus
  via `Filecoin.MpoolPush`. All other Pool semantics (persist journal,
  pending set, nonce derivation, [#47](https://github.com/Reiers/lantern/issues/47)
  reconcile/rebroadcast loop, [#121](https://github.com/Reiers/lantern/pull/121)
  restart-persist) work identically; only the wire transport changes.
  Trust posture is unchanged from [#122](https://github.com/Reiers/lantern/pull/122):
  devnet is single-source by design (operator owns both the devnet
  lotus and the Lantern client). Guarded on `network == build.Devnet`.

- **Devnet mode auto-wires the devnet lotus as the VM bridge** when the
  operator did not pass `--vm-bridge-rpc` explicitly. Fixes
  `eth_getCode` / `eth_call` / `eth_getStorageAt` timeouts on cold state
  (a single-node devnet has no libp2p, so bitswap can't fetch state
  blocks; the daemon fell through to `errBridgeUnconfigured`).

- **New `mpool.Config.Sink`** hook lets the Pool run with a nil pubsub
  instance. When `Sink` is non-nil and `ps` is nil, `New()` skips the
  gossipsub join+subscribe entirely and Publish/Rebroadcast route
  through the sink. Only used by devnet mode; mainnet/calibration paths
  continue to require a pubsub instance and reject nil-pubsub construction.
  5 new unit tests in `net/mpool/sink_test.go` cover: nil-pubsub requires
  Sink; Publish invokes Sink instead of gossipsub with byte-identical
  raw; persist journal entry matches published raw; Close is a no-op on
  nil topic/subscription; sink error surfaces from Publish without
  recording pending.

- **`net/glif.Client.EthChainID`, `.BlockDelaySecs`, `.MpoolPush`** — three
  new methods on the shared JSON-RPC client, used by both `devnet-init`
  (for the boot-time discovery) and the daemon (for the devnet mpool sink).

- **`build.DevnetConfig`** gained two fields: `EthChainID` (uint64) and
  `BlockDelaySecs` (uint64). Older devnet configs written before this
  change have zero values; handlers that need them return an error
  hinting `lantern devnet-init --force` to re-capture from the running
  lotus.

Not in this PR: standalone `cmd/lantern` mpool wiring baseline (a
pre-existing gap discovered during the live-smoke run for this PR).

### Devnet: `--devnet-head-poll-interval` knob (closes [#123](https://github.com/Reiers/lantern/issues/123) findings 8+9)

- **Devnet header-store poll interval now defaults to match block
  cadence instead of the mainnet 30s.** On a single-node docker devnet
  the gossipsub mesh can't form, so head arrives ONLY via RPC polling;
  the mainnet-oriented 30s cadence lags a 4s-epoch devnet by ~7x block
  time (finding 8+9 originally documented lags of ~80 epochs = ~320s).
  On devnet, the daemon now derives the poll interval from
  `build.GetDevnetConfig().BlockDelaySecs` (captured at devnet-init time
  by [#125](https://github.com/Reiers/lantern/pull/125)), falling back to 4s if unavailable.
  Live smoke: cold-boot head lag dropped from ~80 epochs to 4-7 epochs
  sustained (~10x improvement).

- **New `--devnet-head-poll-interval` flag** (cmd/lantern) +
  `Config.DevnetHeadPollInterval` field (pkg/daemon) let operators
  override the derived cadence. Zero (default) means auto: read from
  `BlockDelaySecs`. Ignored on mainnet / calibration (the gossip-primary
  cadence logic stays untouched there).

### Devnet: bridge-first read ordering for eth_* (closes [#123](https://github.com/Reiers/lantern/issues/123) finding 7)

- **`eth_getCode`, `eth_getStorageAt`, and `eth_call` on devnet now bypass
  the local hamt walk and go straight to the auto-wired VMBridge.** On a
  single-node docker devnet the local walk always burns its full retry
  budget (no bitswap peers to fetch cold storage-trie blocks from), then
  falls through to the bridge anyway. The devnet lotus IS the source of
  truth for the devnet chain, so short-circuiting is faster (verified
  live: 34 ms vs 15 s timeout for `eth_getCode`) and semantically identical.
  Guarded on `NetworkName == "devnet" && Bridge != nil` so mainnet /
  calibration paths are unchanged, and so an operator who explicitly
  drops the bridge on devnet still gets a clear `errBridgeUnconfigured`
  instead of a silent hang. 5 new unit tests in
  `rpc/handlers/devnet_bridge_first_test.go` lock in the routing table.

### Added

- **FRC-0089 EC finality calculator** ([#96](https://github.com/Reiers/lantern/issues/96)).
  New `chain/ecfinality` package (ported from lotus, math verbatim so the
  reference test vectors apply unchanged) computes an upper bound on reorg
  probability from **observed** block counts per epoch: on a healthy chain
  the 2^-30 guarantee is met around depth ~30 (~15 min) instead of the
  static worst-case 900 epochs. On-demand + cached per head (an idle node
  pays nothing). Windowed-store aware: a node with a shallow observed
  window reports "not computable" instead of an over-confident number.
  Surfaced on the dashboard dev page (new "EC finality" card) and via
  `Daemon.ECFinality()` for embedded consumers. Semantics for consumers:
  `finalized = max(ec-finalized, f3-finalized)` (matches lotus v2 API).
  New dep: `github.com/rvagg/go-skellam-pmf` (tiny, pure Go, same as
  lotus). TRUST-MODEL.md section 2.7 documents what it does and does NOT
  guarantee.

- **VM-bridge cross-check auditor** ([#98](https://github.com/Reiers/lantern/issues/98)).
  New opt-in `--vm-crosscheck` (requires `--vm-bridge-rpc`): once a minute
  Lantern asks the operator's own Forest/Lotus bridge node for the
  canonical tipset at head-3 and compares it against the local header
  store. A mismatch (state-root-level attack, eclipse, or bug) raises a
  loud `DIVERGE` alarm (log + counters + dashboard card) but is strictly
  **observe-only**: reads stay 100% local, the head path is never blocked
  or rewritten, and bridge lag / null rounds are skipped, never
  false-alarmed. No new trust: the bridge is already trusted for block
  production; this reuses the connection as an auditor. Pragmatic
  precursor to full pure-Go re-execution (#89).

- **Wallet import/export + import-from-Lotus** ([#93](https://github.com/Reiers/lantern/issues/93)).
  `lantern wallet export <addr>` / `wallet import [hex|-]` speak Lotus's
  hex-KeyInfo wire format, so keys round-trip between Lotus and Lantern
  in either direction (pipe `lotus wallet export` straight in). `lantern
  wallet import-lotus <repo>` bulk-imports every `wallet-*` key from a
  Lotus repo keystore (base32 filenames, KeyInfo JSON). Everything lands
  in Lantern's passphrase-protected keystore; nothing is written to disk
  unencrypted.

### Security / head-path hardening

- **Head-source corroboration** ([#80](https://github.com/Reiers/lantern/issues/80) part 2).
  The ingestor now (optionally) requires a candidate head to have been
  forwarded by **N distinct gossip peers** before adopting it. Gossipsub
  deduplicates messages before subscribers see them, so the corroboration
  votes are counted where every copy IS visible: a pubsub `RawTracer`
  records the forwarding peer of the first delivery and of every duplicate,
  per block CID (`blockpub.CorroborationTracker`). A trusted floor peer
  (the connmgr-protected bootstrap/beacon/direct set from #80 part 1)
  counts as a super-vote, and the requirement clamps to the connected-peer
  count so a small node never wedges; an uncorroborated block is retried
  briefly (duplicates arrive within ~1s on a healthy mesh), then left to
  the polling Sync safety net. Off by default on Light/PDP; the Full tier
  defaults to 2 distinct sources (`--head-corroboration-peers`, embedded:
  `Config.HeadCorroborationPeers`). New `held_uncorrob` ingestor stat on
  the dashboard dev page (plus previously-invisible `rejected_lighter` /
  `held_diverged`).
- **Per-topic gossipsub score parameters** ([#97](https://github.com/Reiers/lantern/issues/97)).
  Lantern set Lotus's global peer-score params (incl. IP-colocation
  penalties) but left the per-topic map empty, so a peer that never
  usefully delivered anything scored the same as one that consistently
  delivered blocks first. The `/fil/blocks` + `/fil/msgs` topics now carry
  Lotus's exact `TopicScoreParams` (first-delivery credit, invalid-message
  penalties). This is what makes #80's "distinct **scored** peers"
  meaningful against Sybil swarms: freshly-dialed attacker peers have no
  delivery history, score ~0, and decay out of the mesh.

## v1.8.5 (2026-06-30)

**Head catch-up + bridge-off PDP proving robustness, and head fork-choice
hardening.** A bridge-off node could wedge its head ~10-20 epochs behind the
chain tip and then fail PDP proving with "cannot draw randomness from future
epoch" (reported on v1.8.4-m). Root-caused to two stacked bugs plus a
fork-choice gap on the running head.

### Fixed

- **Head catch-up no longer wedges behind the tip** ([#83](https://github.com/Reiers/lantern/issues/83)).
  The #71 gossip-fresh skip suspended the polling Sync whenever gossip
  installed any block recently — but a node whose gossip is fresh-but-lagging
  (installing some blocks while skipping head+N>1 blocks it can't backfill)
  would then have neither path reach the tip. The skip is now **lag-aware**:
  it consults the gossip-observed tip (`blockingest.ObservedHead()`) and only
  skips the catch-up poll when the store head is within a small tolerance of
  it, so a lagging node resumes catch-up. Uses the gossip-observed tip, so
  no extra upstream RPC — #71's 429-protection is preserved at the tip.

- **Bridge-off PDP prove randomness** ([#82](https://github.com/Reiers/lantern/issues/82)).
  `tipsetForRandomness` compared the requested epoch against the frozen boot
  anchor (`Trusted.Epoch`, which never advances) instead of the live header
  head, and the only fallback was bridge-only — so bridge-off nodes failed
  outright and burned the prove task's retry budget. The ceiling is now the
  live head, and when the requested epoch is within a small window above it
  (normal sync catch-up) the call waits briefly (bounded) for the header sync
  to reach it, then draws locally. No bridge required. Genuinely-future
  epochs still error promptly.

### Added

- **Heaviest-ParentWeight fork choice on the running gossip head**
  ([#79](https://github.com/Reiers/lantern/issues/79)). The head ingestor
  advanced head on height-fence + parent-linkage only, so an eclipsed peer
  table could feed parent-linked, height-advancing blocks on a
  valid-but-lighter fork and walk a node onto it. Lantern now applies
  Filecoin's fork-choice rule: adopt a candidate as head only when its
  `ParentWeight` strictly exceeds the current head's. A competing lighter
  fork is rejected (counted as `rejectedLighter`). Pure header arithmetic —
  no proof verification, no ffi. Raises the eclipse cost from "spin up N
  sybil peers" to "out-weight the real chain." Does not fully close the
  un-finalized-tip split against an adversary with real power — that's F3.

- **Un-evictable trusted peer floor** ([#80](https://github.com/Reiers/lantern/issues/80)).
  The trusted bootstrap/beacon/direct-peer set is now `connmgr`-protected,
  so the connection-manager trim path can never drop it. An attacker
  flooding the node with dials can no longer fully replace the peer table
  with peers it controls — the honest floor survives, keeping the heavier
  canonical chain reachable. Complements #79 (which makes a lighter fork
  unadoptable). Head-source diversity (≥N distinct peers) is a tracked
  follow-up.

- **Prefetch-on-send** ([#50](https://github.com/Reiers/lantern/issues/50)).
  When `eth_sendRawTransaction` publishes a tx locally, its message/receipt
  blocks are warmed into the Bitswap cache in the background so the
  follow-up receipt poll resolves locally instead of racing a cold
  cross-peer fetch. Closes the residual write-confirm availability gap.

- **Explicit bridge-off head source** ([#50](https://github.com/Reiers/lantern/issues/50)).
  New `FallbackRPC` (override the upstream RPC, e.g. your own Forest) and
  `NoFallbackRPC` (remove the upstream RPC entirely — head from gossipsub,
  cold blocks from gateway+Bitswap). Previously a bridge-off node silently
  fell back to Glif when gossip stalled, a hidden third-party dependency;
  now a stall surfaces as an observable stalled head. Refuses to start if
  `NoFallbackRPC` is set without libp2p (no head source).

### Changed

- **`TRUST-MODEL.md` §2.1 corrected for accuracy**
  ([#81](https://github.com/Reiers/lantern/issues/81)). The section claimed
  election-proof and weight were re-verified on every header; it now states
  precisely what is verified (CID integrity, signature shape, parent linkage,
  heaviest-ParentWeight fork choice) vs what is not (election-proof VRF,
  winning-PoSt, message re-execution) and why (no-ffi design), and points at
  F3 + the boot quorum as what carries head trust.

## v1.8.4 (2026-06-29)

**Fix: standalone `lantern daemon` could not fetch cold blocks over Bitswap.**
The standalone CLI constructed its Bitswap client without the Filecoin protocol
prefix, so it negotiated the boxo/IPFS default `/ipfs/bitswap/...` instead of
Filecoin's `/chain/ipfs/bitswap/...`. Every mainnet/calibration peer rejected
the stream ("protocols not supported: /ipfs/bitswap/..."), so Bitswap served
zero blocks and the HTTP gateway carried the entire cold-block tail. The
embedded daemon (`pkg/daemon`, used by Curio Core / maxboom) already set the
prefix; only the standalone path was affected.

### Fixed

- **Bitswap protocol prefix on the standalone daemon** — set
  `ProtocolPrefix: network.BitswapProtocolPrefix()` (`/chain`) on the
  `cmd/lantern` Bitswap client. Verified on mainnet: Bitswap now serves cold
  state blocks from the swarm (0 → tens of blocks under a 300-read load), and
  Glif stays at zero. ([#50](https://github.com/Reiers/lantern/issues/50))

### Added

- **Dashboard: live Bitswap detail on the dev page.** The "Block source
  counters" card now shows Bitswap blocks served, bytes in, and want failures
  (5s auto-refresh) alongside the per-source hit table, so operators can
  confirm the swarm is carrying cold blocks rather than the gateway.

## v1.8.3 (2026-06-29)

**Bridge-off RPC parity for stock Curio.** Upstream's PDP-only Curio build
("maxboom", filecoin-project/curio#1311) embeds Lantern over plain JSON-RPC
with **no `--vm-bridge-rpc`**. Several RPC methods still forwarded to the VM
bridge and therefore hard-failed bridge-off. (Curio Core was never affected:
it reads and writes through the embedded VMBridge seam.) This release serves
the remaining PDP read / event / write methods from local state, so a
bridge-off node runs the PDP hot path with zero Glif. No wire/protocol
changes; the `pkg/daemon` and `wallet` public APIs are unchanged.

### Added (local-first, all with graceful bridge fallback)

- **#74 — local `eth_getCode`.** Resolves contract bytecode from live-head
  EVM actor state (CID + hash verified). Returns `0x` for EOAs / non-EVM /
  unknown addresses. Unblocks every `ethclient.CodeAt` contract-presence
  check (PDPVerifier / FWSS / ServiceProviderRegistry / USDFC) bridge-off.
- **#73 — local `eth_getLogs`.** Decodes per-receipt event AMTs into ETH
  logs (the `t1..t4` / `d` recipe, matching Lotus), so PDP settlement and
  dataset watchers plus FilecoinPay rail indexing run with no bridge.
  Bounded to a 24h block range; falls back for older/gapped ranges.
- **#75 — local `eth_getStorageAt` + `eth_getBlockByHash`.** Storage slots
  from the contract KAMT; recent blocks resolved by hash over a bounded
  header-store window.
- **#47 — mpool pending → confirm → rebroadcast loop.** A published-but-
  unmined message is now rebroadcast (identical bytes, same nonce/CID) once
  past a confidence window, dropped when it lands, and surfaced as **failed**
  (with an `OnFailed` callback) after max retries — instead of silently
  stalling and blocking the sender's later nonces. No re-signing, no RBF
  (explicitly out of scope). Wired on the embedded daemon head tick.

### Fixed

- **#71 — redundant Glif `ChainHead` poll under live gossipsub.** A
  standalone node with gossipsub healthy still polled Glif every 6s and got
  rate-limited (HTTP 429). The polling Sync now skips its upstream poll when
  gossip is keeping the store head fresh, and the standalone daemon relaxes
  its sync interval to 30s when libp2p is enabled (matching the embedded
  daemon). Glif is a true catch-up fallback again.
- **#50 — message/receipt block availability bridge-off.** `StateSearchMsg`
  wraps its block fetch in the retrying getter, and the #47 reconcile loop
  warms each in-flight tx's message/receipt blocks on every head, so the
  write-confirm path resolves without Glif.

### Internal

- `state/amt`: `ForEachRaw` (v4 AMT value iteration) for the events AMT.
- `chain/msgsearch`: exported `OrderedMessageCIDs` + `FindChild` so the logs
  path pairs receipts/events with tx hashes in canonical application order.

Tracking umbrella: #76. gofmt + `go vet` + full build clean; hermetic suite
green; `net/mpool` race-clean.

## v1.8.2 (2026-06-29)

Read-path coverage fix. Field-reported: a node running **stock upstream Curio**
behind Lantern with no VM bridge failed its `Settle` task and provider lookups
with `FEVM method requires --vm-bridge-rpc pointing at a Forest/Lotus node`. No
protocol/wire changes, no new external dependencies.

### Fixed

- **#69 — built-in per-network FEVM warm-set.** The state prefetcher only
  warmed the contract addresses its *consumer* injected via
  `Config.FEVMPrefetchAddrs`. **curio-core injects that set itself**
  (`cmd/curio-core/fevm_prefetch.go` — PDPVerifier, FWSS, ServiceProviderRegistry,
  USDFC), which is why bridge-off reads have always worked under curio-core.
  **Stock upstream Curio injects nothing**, so the prefetcher never started, and
  every contract `eth_call` (e.g. the Settle task's
  `ServiceProviderRegistry.getProviderByAddress` / `isRegisteredProvider`)
  local-missed, fell back to the bridge, and — with no bridge configured —
  errored. Lantern now ships its own built-in per-network warm-set of the
  well-known PDP contract proxies (PDPVerifier, FWSS, ServiceProviderRegistry,
  USDFC; mainnet + calibration), merges it with any consumer-supplied addresses
  (consumer wins ordering, de-duped by canonical form), and starts the
  prefetcher whenever the merged set is non-empty. The zero-Glif read path now
  works for **any** Lotus-API consumer with no wiring and no `--vm-bridge-rpc`.
  Built-in addresses are kept in sync with `filecoin-project/curio`
  `pdp/contract/addresses.go`. Distinct from the v1.8.1 sync fixes (#53/#68):
  those addressed desync, this is read-path coverage.

## v1.8.1 (2026-06-29)

Sync resilience + chain-watcher fixes. Two field-reported bugs that together
made a node fall behind live head and then stall its consumer's chain watcher.
No protocol/wire changes, no new external dependencies.

### Fixed

- **#53 — header backfill off the Glif critical path.** Parent backfill (for
  blocks landing at `head+N`) was served by Glif `FetchBlock` with an 8s timeout
  in both the sync agent and the gossip ingestor; a slow/rate-limited Glif drove
  `backfillFail` up and desynced the node (surfacing downstream as e.g.
  `cannot draw randomness from future epoch ... (head ...)`). Backfill is now
  served from the combined bitswap+gateway content-addressed fetcher, Glif as
  last resort; `HeadEpoch`/`TipsetCIDsByHeight` stay RPC-shaped (gossipsub
  supplies live heads). Fetcher resolved lazily to see the bitswap-enabled
  fetcher rebuilt after libp2p start.