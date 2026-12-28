#!/usr/bin/env bash
# proverate: query Curio-PDP YugabyteDB for prove task outcomes in a
# window, bucketed by cause. Operators can re-run on their own node.
#
# Usage:
#   proverate.sh <hours> [output.json]
#
# Env (defaults match a stock Curio compose stack):
#   PGHOST=127.0.0.1 PGPORT=5433 PGUSER=yugabyte PGDATABASE=yugabyte
#   CURIO_SCHEMA=curio
#   PDP_FROM_ADDRESS=  (optional; filter to a single Curio wallet when the
#                       db serves multiple instances)
#
# Output: JSON to stdout (or the second argument). Shape:
#   {
#     "window_hours": 24,
#     "generated_at": "2026-11-30T17:00:00Z",
#     "from_address_filter": null,
#     "totals": { "sent": 312, "confirmed": 309, "reverted": 3, "unbroadcast": 0 },
#     "by_cause": { "settleRail exit 7": 2, "ProvingPeriodPassed": 1 },
#     "by_hour": [ { "hour": "2026-11-30T16:00:00Z", "sent": 13, "reverted": 0 }, ... ],
#     "sample_reverts": [ { "tx": "0x...", "reason": "..." }, ... ]
#   }
set -euo pipefail

HOURS="${1:-24}"
OUT="${2:-/dev/stdout}"

PGHOST="${PGHOST:-127.0.0.1}"
PGPORT="${PGPORT:-5433}"
PGUSER="${PGUSER:-yugabyte}"
PGDATABASE="${PGDATABASE:-yugabyte}"
SCHEMA="${CURIO_SCHEMA:-curio}"
FROM_FILTER="${PDP_FROM_ADDRESS:-}"

export PGHOST PGPORT PGUSER PGDATABASE PGPASSWORD="${PGPASSWORD:-}"

# Two run modes:
#   1. YSQLSH_CMD set (e.g. "docker exec -i skiff-yugabyte ysqlsh") -> use it
#   2. default: psql on PATH, uses PGHOST/PGPORT/PGUSER/PGDATABASE
YSQLSH_CMD="${YSQLSH_CMD:-}"
if [[ -z "$YSQLSH_CMD" ]]; then
  if ! command -v psql >/dev/null; then
    echo "proverate: psql not found. Install postgresql-client, or set YSQLSH_CMD='docker exec -i <yugabyte-container> ysqlsh'." >&2
    exit 2
  fi
  YSQLSH_CMD="psql"
fi
if ! command -v jq >/dev/null; then
  echo "proverate: jq not found." >&2
  exit 2
fi

addr_filter=""
if [[ -n "$FROM_FILTER" ]]; then
  addr_filter="AND lower(s.from_address) = lower('$FROM_FILTER')"
fi

# All eth sends in the window that look like PDP activity. Curio tags its
# send_reason with the task shape; we match pdp-prove (the prove tasks)
# and settle-rail (the payment-rail settlement that funds continued
# proving). Change these filters if your Curio version uses different
# labels; run \\d message_sends_eth and SELECT DISTINCT send_reason ...
# to see yours.
sql=$(cat <<SQL
SET search_path TO ${SCHEMA};
WITH sends AS (
  SELECT s.signed_hash, s.send_time, s.send_reason, s.send_success,
         s.from_address, w.tx_success, w.tx_status, w.tx_receipt,
         w.confirmed_block_number
  FROM ${SCHEMA}.message_sends_eth s
  LEFT JOIN ${SCHEMA}.message_waits_eth w
    ON w.signed_tx_hash = s.signed_hash
  WHERE s.send_time >= now() - interval '${HOURS} hours'
    AND s.send_reason IN ('pdp-prove', 'pdp-proving-period', 'pdp-proving-init',
                            'settleRail',
                            'pdp-addpieces', 'pdp-create-and-add', 'pdp-mkdataset',
                            'pdp-terminate-data-set', 'pdp-terminate-service', 'pdp-cleanup-pieces')
    ${addr_filter}
),
classified AS (
  SELECT *,
    CASE
      WHEN NOT send_success THEN 'unbroadcast'
      WHEN confirmed_block_number IS NULL THEN 'pending'
      WHEN tx_success THEN 'confirmed'
      ELSE 'reverted'
    END AS outcome,
    CASE
      WHEN tx_success IS FALSE AND tx_receipt IS NOT NULL
        THEN COALESCE(tx_receipt->>'revertReason', tx_status, 'unknown-revert')
      ELSE NULL
    END AS revert_cause
  FROM sends
)
SELECT json_build_object(
  'window_hours', ${HOURS}::int,
  'generated_at', to_char(now() at time zone 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
  'from_address_filter', nullif('$FROM_FILTER', ''),
  'totals', (
    SELECT json_build_object(
      'sent',        count(*),
      'confirmed',   count(*) filter (WHERE outcome = 'confirmed'),
      'reverted',    count(*) filter (WHERE outcome = 'reverted'),
      'unbroadcast', count(*) filter (WHERE outcome = 'unbroadcast'),
      'pending',     count(*) filter (WHERE outcome = 'pending')
    ) FROM classified
  ),
  'by_send_reason', (
    SELECT json_object_agg(send_reason, counts) FROM (
      SELECT send_reason, json_build_object(
        'sent',      count(*),
        'confirmed', count(*) filter (WHERE outcome = 'confirmed'),
        'reverted',  count(*) filter (WHERE outcome = 'reverted')
      ) AS counts
      FROM classified GROUP BY send_reason
    ) t
  ),
  'by_cause', (
    SELECT COALESCE(json_object_agg(revert_cause, c), '{}'::json) FROM (
      SELECT revert_cause, count(*) AS c
      FROM classified
      WHERE revert_cause IS NOT NULL
      GROUP BY revert_cause
    ) t
  ),
  'by_hour', (
    SELECT json_agg(row) FROM (
      SELECT json_build_object(
        'hour',      to_char(date_trunc('hour', send_time) at time zone 'UTC', 'YYYY-MM-DD"T"HH24:00:00"Z"'),
        'sent',      count(*),
        'confirmed', count(*) filter (WHERE outcome = 'confirmed'),
        'reverted',  count(*) filter (WHERE outcome = 'reverted')
      ) AS row
      FROM classified
      GROUP BY date_trunc('hour', send_time)
      ORDER BY date_trunc('hour', send_time)
    ) t
  ),
  'sample_reverts', (
    SELECT COALESCE(json_agg(row), '[]'::json) FROM (
      SELECT json_build_object(
        'tx',        signed_hash,
        'at',        to_char(send_time at time zone 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
        'reason',    revert_cause,
        'send_reason', send_reason
      ) AS row
      FROM classified
      WHERE outcome = 'reverted'
      ORDER BY send_time DESC LIMIT 20
    ) t
  )
);
SQL
)

# -A unaligned, -t tuples-only, -q quiet (no command tags like 'SET')
# The SQL body has the SET search_path up front, so one -c round trip.
if [[ "$YSQLSH_CMD" == "psql" ]]; then
  psql -h "$PGHOST" -p "$PGPORT" -U "$PGUSER" -d "$PGDATABASE" \
    -Atq <<<"${sql}" | jq . > "${OUT}"
else
  $YSQLSH_CMD -Atq <<<"${sql}" | jq . > "${OUT}"
fi
