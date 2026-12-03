#!/usr/bin/env bash
# paired-run: run curioburst + proverate + footprint for a duration against
# whichever chain backend currently serves the Curio-PDP under test, write
# to an output dir, emit a summary.md. Run once per backend (Lantern then
# Lotus) with a backend swap in between; the two output dirs are the
# comparison inputs.
#
# Usage:
#   paired-run.sh <duration> <outdir>
#
# Required env:
#   CHAIN_BACKEND   free-form label ('lantern' | 'lotus' | 'forge'),
#                   recorded in env.json
#   CHAIN_RPC       websocket URL of the chain node under test
#                   (e.g. ws://127.0.0.1:12377/rpc/v1 for lantern)
#
# Optional env:
#   CHAIN_HTTP      HTTP URL for Filecoin.* calls (default: derived from
#                   CHAIN_RPC)
#   CHAIN_TOKEN     bearer token for the chain node
#   REF_RPC         reference endpoint (default: calibration glif)
#   BURST_N         data sets per burst (default 30)
#   FOOTPRINT_UNIT  systemd unit name for the backend (for /proc sampling)
#   FOOTPRINT_CONTAINER  docker container name for the backend
#   FOOTPRINT_DATA_DIR   state dir to 'du -sb' each sample
#   PDP_FROM_ADDRESS     Curio PDP wallet, if the yugabyte serves >1 node
set -euo pipefail

DURATION="${1:?duration required, e.g. 24h or 4h}"
OUTDIR="${2:?outdir required}"

: "${CHAIN_BACKEND:?set CHAIN_BACKEND=lantern|lotus|forge}"
: "${CHAIN_RPC:?set CHAIN_RPC=ws://...}"

REF_RPC="${REF_RPC:-https://api.calibration.node.glif.io/rpc/v1}"
BURST_N="${BURST_N:-30}"

mkdir -p "$OUTDIR"
cd "$(dirname "$0")"
HERE="$(pwd)"

# Capture environment first so the reader knows what was running.
cat > "$OUTDIR/env.json" <<EOF
{
  "backend": "$CHAIN_BACKEND",
  "chain_rpc": "$CHAIN_RPC",
  "ref_rpc": "$REF_RPC",
  "duration": "$DURATION",
  "burst_n": $BURST_N,
  "started_at": "$(date -u +%Y-%m-%dT%H:%M:%SZ)",
  "host": "$(hostname)",
  "kernel": "$(uname -sr)",
  "cpu_model": "$(awk -F: '/model name/{print $2; exit}' /proc/cpuinfo 2>/dev/null | sed 's/^ //' || sysctl -n machdep.cpu.brand_string 2>/dev/null || echo unknown)",
  "mem_total_bytes": $(awk '/MemTotal/{print $2*1024; exit}' /proc/meminfo 2>/dev/null || echo 0),
  "lantern_sha": "$(git -C ../.. rev-parse HEAD 2>/dev/null || echo unknown)",
  "lantern_tag": "$(git -C ../.. describe --tags --always 2>/dev/null || echo unknown)"
}
EOF

echo "[paired-run] $CHAIN_BACKEND -> $OUTDIR, duration $DURATION"

# Fire footprint sampler in the background if we know how to find the pid.
FP_PID=""
if [[ -n "${FOOTPRINT_UNIT:-}${FOOTPRINT_CONTAINER:-}" ]]; then
  CONTAINER="${FOOTPRINT_CONTAINER:-}" UNIT="${FOOTPRINT_UNIT:-}" \
    DATA_DIR="${FOOTPRINT_DATA_DIR:-}" \
    bash "$HERE/footprint/footprint.sh" "$DURATION" "$OUTDIR/footprint.csv" &
  FP_PID=$!
  echo "[paired-run] footprint sampler pid $FP_PID"
fi

# curioburst runs for the full duration and writes JSON.
# Operators without Go installed can set CURIOBURST_BIN to a pre-built binary
# (e.g. cross-compiled on another host and scp'd over).
if [[ -n "${CURIOBURST_BIN:-}" && -x "${CURIOBURST_BIN}" ]]; then
  "$CURIOBURST_BIN" \
    -rpc "$CHAIN_RPC" \
    ${CHAIN_HTTP:+-http "$CHAIN_HTTP"} \
    ${CHAIN_TOKEN:+-token "$CHAIN_TOKEN"} \
    -ref "$REF_RPC" \
    -n "$BURST_N" \
    -duration "$DURATION" \
    -warmup 3 \
    -json "$OUTDIR/curioburst.json" \
    2>&1 | tee "$OUTDIR/curioburst.log"
else
  pushd "$HERE/curioburst" >/dev/null
  go run . \
    -rpc "$CHAIN_RPC" \
    ${CHAIN_HTTP:+-http "$CHAIN_HTTP"} \
    ${CHAIN_TOKEN:+-token "$CHAIN_TOKEN"} \
    -ref "$REF_RPC" \
    -n "$BURST_N" \
    -duration "$DURATION" \
    -warmup 3 \
    -json "$OUTDIR/curioburst.json" \
    2>&1 | tee "$OUTDIR/curioburst.log"
  popd >/dev/null
fi

# proverate is point-in-time; run it after curioburst so the window
# matches the just-finished curioburst run.
bash "$HERE/proverate/proverate.sh" "${DURATION%[hms]}" "$OUTDIR/proverate.json" || {
  echo "[paired-run] proverate failed; continuing with partial data" >&2
}

# Wait on footprint sampler if we started one.
if [[ -n "$FP_PID" ]]; then
  wait "$FP_PID" || true
fi

# Build a markdown summary. Keeps it small on purpose; the JSON is the
# authoritative record.
python3 - "$OUTDIR" <<'PY' || true
import json, os, sys, csv
d = sys.argv[1]
def load(name):
    p = os.path.join(d, name)
    if not os.path.exists(p): return None
    try:
        with open(p) as f: return json.load(f)
    except Exception as e:
        return {"_error": str(e)}

env = load("env.json") or {}
cb = load("curioburst.json") or {}
pr = load("proverate.json") or {}

lines = []
lines.append(f"# paired-run summary: {env.get('backend','?')}")
lines.append("")
lines.append(f"- started: {env.get('started_at','?')}")
lines.append(f"- duration: {env.get('duration','?')}")
lines.append(f"- lantern tag: {env.get('lantern_tag','?')} ({env.get('lantern_sha','?')[:12]})")
lines.append(f"- host: {env.get('host','?')} ({env.get('cpu_model','?')})")
lines.append("")
lines.append("## chain read burst")
rows = cb.get("rows", [])
if rows:
    lines.append("| method | n | err% | p50 ms | p99 ms | max ms |")
    lines.append("|---|---:|---:|---:|---:|---:|")
    for r in rows:
        lines.append(f"| `{r['method']}` | {r['n']} | {100*r['err_rate']:.2f} | {r['p50_ms']:.1f} | {r['p99_ms']:.1f} | {r['max_ms']:.1f} |")
hl = cb.get("head_lag")
if hl:
    lines.append("")
    lines.append(f"**head age (wall-clock):** node p50 {hl.get('node_p50_s',0):.1f}s, p95 {hl.get('node_p95_s',0):.1f}s, max {hl.get('node_max_s',0):.1f}s; slow samples (>=45s): {hl.get('slow_samples',0)}")
lines.append("")
lines.append(f"**correctness:** {cb.get('mismatches','?')} view mismatches vs reference")
lines.append("")

lines.append("## prove outcomes")
tot = pr.get("totals", {})
if tot:
    lines.append(f"- sent: {tot.get('sent',0)}")
    lines.append(f"- confirmed: {tot.get('confirmed',0)}")
    lines.append(f"- reverted: {tot.get('reverted',0)}")
    lines.append(f"- unbroadcast: {tot.get('unbroadcast',0)}")
    lines.append(f"- pending: {tot.get('pending',0)}")
    bc = pr.get("by_cause", {}) or {}
    if bc:
        lines.append("")
        lines.append("revert causes:")
        for k, v in sorted(bc.items(), key=lambda x: -x[1]):
            lines.append(f"- {k}: {v}")

lines.append("")
lines.append("## footprint")
fp = os.path.join(d, "footprint.csv")
if os.path.exists(fp):
    rss = []; cpu = []; disk = []
    with open(fp) as f:
        for row in csv.DictReader(f):
            try: rss.append(int(row["rss_bytes"]))
            except: pass
            try: cpu.append(float(row["cpu_pct"]))
            except: pass
            try: disk.append(int(row["disk_bytes"]))
            except: pass
    def pct(v, p):
        if not v: return 0
        v = sorted(v); return v[int((len(v)-1)*p)]
    if rss:
        lines.append(f"- RSS p50 {pct(rss,.5)/1e9:.2f} GB, p95 {pct(rss,.95)/1e9:.2f} GB, peak {max(rss)/1e9:.2f} GB")
    if cpu:
        lines.append(f"- CPU p50 {pct(cpu,.5):.1f}%, p95 {pct(cpu,.95):.1f}%, peak {max(cpu):.1f}%")
    if disk and disk[0] and disk[-1]:
        lines.append(f"- disk grew {(disk[-1]-disk[0])/1e9:+.2f} GB over window ({disk[0]/1e9:.2f} -> {disk[-1]/1e9:.2f})")

open(os.path.join(d, "summary.md"), "w").write("\n".join(lines) + "\n")
print("[paired-run] wrote", os.path.join(d, "summary.md"))
PY

echo "[paired-run] done. summary at $OUTDIR/summary.md"
