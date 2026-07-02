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

  # Covers mirror: /covers (mounted read-only) holds admin-uploaded artwork —
  # franchise/series/container posters, playlist covers — which exists NOWHERE
  # else (unlike album art / portraits, which refetch automatically). A single
  # incremental mirror (cp -au: only new/changed files), not dated tarballs —
  # the cache can be gigabytes and one copy is enough to survive volume loss.
  if [ -d /covers ]; then
    mkdir -p "$BACKUP_DIR/covers"
    if cp -au /covers/. "$BACKUP_DIR/covers/" 2>/dev/null; then
      echo "[backup] covers mirror updated"
    else
      echo "[backup] covers mirror FAILED" >&2
    fi
  fi
  sleep "$((INTERVAL_HOURS * 3600))"
done
