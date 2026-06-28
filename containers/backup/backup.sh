#!/bin/sh
# Periodic pg_dump with retention (stage 16). Runs in the `backup` container.
# Env: PGHOST, PGUSER, PGPASSWORD, PGDATABASE, BACKUP_DIR, KEEP, INTERVAL_HOURS.
set -eu

BACKUP_DIR="${BACKUP_DIR:-/backups}"
KEEP="${KEEP:-30}"
INTERVAL_HOURS="${INTERVAL_HOURS:-12}"
mkdir -p "$BACKUP_DIR"

while true; do
  ts="$(date -u +%Y%m%dT%H%M%SZ)"
  out="$BACKUP_DIR/${PGDATABASE}_${ts}.dump"
  echo "[backup] dumping to $out"
  if pg_dump -Fc -h "$PGHOST" -U "$PGUSER" -d "$PGDATABASE" -f "$out"; then
    echo "[backup] ok"
  else
    echo "[backup] FAILED" >&2
  fi
  # Retention: keep the newest $KEEP dumps.
  ls -1t "$BACKUP_DIR"/${PGDATABASE}_*.dump 2>/dev/null | tail -n +$((KEEP + 1)) | xargs -r rm -f
  sleep "$((INTERVAL_HOURS * 3600))"
done
