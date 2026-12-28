#!/usr/bin/env bash
# footprint: sample the chain backend process's resource footprint every
# INTERVAL seconds and append to a CSV. Works with either a Docker-managed
# backend (set CONTAINER=name) or a host process (set PID=number, or
# UNIT=systemd-unit for a systemd user/service unit).
#
# Usage:
#   footprint.sh <duration> <output.csv>
#
# Env:
#   INTERVAL=30             sample interval, seconds
#   CONTAINER=              docker container name to sample via 'docker stats'
#   PID=                    numeric PID to sample via /proc
#   UNIT=                   systemd unit to resolve into a PID via systemctl show
#   DATA_DIR=               optional path whose 'du -s' is sampled each tick
#
# CSV columns:
#   ts_utc,rss_bytes,cpu_pct,disk_bytes
#
# Design notes:
#   - 'docker stats --no-stream' takes ~2s per call because Docker
#     calculates CPU over a sample window; that's fine at 30s cadence.
#   - CPU% from /proc is an instantaneous delta between two reads of
#     /proc/<pid>/stat, normalised against jiffies elapsed. Matches
#     'top -p' and 'docker stats'.
#   - Disk sampling uses 'du -sb' on DATA_DIR. If DATA_DIR is the chain
#     backend's state root (lantern: ~/.lantern; lotus: ~/.lotus), the
#     growth curve shows chain index / snapshot churn.
set -euo pipefail

DURATION="${1:?duration required, e.g. 24h}"
OUT="${2:?output csv path required}"
INTERVAL="${INTERVAL:-30}"
CONTAINER="${CONTAINER:-}"
PID="${PID:-}"
UNIT="${UNIT:-}"
DATA_DIR="${DATA_DIR:-}"

if [[ -z "$CONTAINER" && -z "$PID" && -z "$UNIT" ]]; then
  echo "footprint: set CONTAINER=, PID=, or UNIT=." >&2
  exit 2
fi

resolve_pid() {
  if [[ -n "$PID" ]]; then echo "$PID"; return; fi
  if [[ -n "$UNIT" ]]; then
    systemctl --user show -p MainPID --value "$UNIT" 2>/dev/null \
      || systemctl show -p MainPID --value "$UNIT"
    return
  fi
  if [[ -n "$CONTAINER" ]]; then
    docker inspect -f '{{.State.Pid}}' "$CONTAINER"
  fi
}

# One /proc/stat read; returns total CPU jiffies.
total_jiffies() {
  awk '/^cpu /{ t=0; for (i=2; i<=NF; i++) t += $i; print t; exit }' /proc/stat
}

# /proc/<pid>/stat utime+stime jiffies.
proc_jiffies() {
  awk '{ print $14 + $15 }' "/proc/$1/stat" 2>/dev/null || echo 0
}

# Convert a duration suffix (s/m/h) to seconds.
dur_s() {
  case "$1" in
    *h) echo $(( ${1%h} * 3600 )) ;;
    *m) echo $(( ${1%m} * 60 )) ;;
    *s) echo ${1%s} ;;
    *)  echo "$1" ;;
  esac
}

end=$(( $(date +%s) + $(dur_s "$DURATION") ))

echo "ts_utc,rss_bytes,cpu_pct,disk_bytes" > "$OUT"

prev_pj=
prev_tj=
while [[ $(date +%s) -lt $end ]]; do
  ts=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  pid=$(resolve_pid 2>/dev/null || true)

  rss=0; cpu=0
  if [[ -n "$pid" && "$pid" != "0" && -r "/proc/$pid/status" ]]; then
    rss_kb=$(awk '/^VmRSS:/ {print $2}' "/proc/$pid/status" 2>/dev/null || echo 0)
    rss=$(( rss_kb * 1024 ))
    pj=$(proc_jiffies "$pid")
    tj=$(total_jiffies)
    ncpu=$(nproc)
    if [[ -n "$prev_pj" ]]; then
      dpj=$(( pj - prev_pj ))
      dtj=$(( tj - prev_tj ))
      if (( dtj > 0 )); then
        cpu=$(awk -v a="$dpj" -v b="$dtj" -v n="$ncpu" 'BEGIN{ printf "%.2f", (a/b)*100*n }')
      fi
    fi
    prev_pj=$pj
    prev_tj=$tj
  fi

  disk=0
  if [[ -n "$DATA_DIR" && -d "$DATA_DIR" ]]; then
    disk=$(du -sb "$DATA_DIR" 2>/dev/null | awk '{print $1}')
    disk="${disk:-0}"
  fi

  echo "$ts,$rss,$cpu,$disk" >> "$OUT"
  sleep "$INTERVAL"
done
