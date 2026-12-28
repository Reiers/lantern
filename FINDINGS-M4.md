# Field trial findings

**Open log. Updated as reports arrive. Negative results count.**

This is the public record of every storage provider who attempted to run Lantern
as their chain node: what hardware they were on, whether it built, whether PDP
ran, what blocked them, and what they had to work around.

The deliverable here is **the log itself**, not an adoption number. "Five
providers tried it, three hit the same blocker" is the useful sentence, because
it tells us what to fix. A provider who gave up after twenty minutes teaches us
more than one who had a quiet afternoon.

**Want to take part?** The guide, the grant and the report form are at
**<https://golantern.io/test/>**. Reports are paid, including the ones that say
it did not work.

**Release under test:** v1.10.2
**Window opened:** 2026-12-28

---

## Summary

| | Count |
|---|---|
| Providers contacted | 0 |
| Attempted a build | 0 |
| Reached a running daemon | 0 |
| Ran PDP against it | 0 |
| Still running it | 0 |

Regions covered: none yet.

---

## Reports

> No reports yet. The window just opened.

Each report lands here in this shape:

### `<provider>` — `<date>`

| | |
|---|---|
| **Operator** | handle, and provider ID if they have one |
| **Region** | EU / NA / APAC |
| **Network** | calibration or mainnet |
| **Hardware** | cores, RAM, disk, bare metal / VM / container |
| **OS** | distribution and version |
| **Curio** | version, and whether it was an existing deployment or fresh |
| **Previously** | what they were running before: Lotus, Forest, a hosted RPC |
| **Build** | worked / failed, and how long it took |
| **Daemon** | reached a synced head: yes / no |
| **PDP** | proved successfully: yes / no / not attempted |
| **Still running** | yes / no, and why not |

**What happened.** Their words where possible, not our paraphrase.

**Blockers.** Each one linked to the issue it became.

**Workarounds.** What they had to do that the docs did not tell them.

---

## Recurring blockers

Anything hit by more than one provider gets promoted here, because a pattern is
worth more than a pile of individual reports. Each entry links to the issue
opened for it, with reproduction steps.

> Nothing yet.

---

## Contact log

Every provider approached, including the ones who said no or never answered.
Silence is data: if most of the people we contact never reply, that is a finding
about the pitch, not about the software.

| Date | Provider | Region | Channel | Outcome |
|---|---|---|---|---|
| | | | | |

---

## Already known

Before filing anything, check **[KNOWN-ISSUES.md](KNOWN-ISSUES.md)**. The gaps we
already know about are written down there so testers spend their time finding new
things rather than rediscovering old ones.

The one most likely to be noticed: a *successful* `eth_estimateGas` returns a
conservative heuristic rather than a metered number
([#183](https://github.com/Reiers/lantern/issues/183)). Reverts are detected
correctly, which is the part that matters for not broadcasting doomed
transactions.
