#!/bin/sh
# Periodic pg_dump with retention (stage 16). Runs in the `backup` container.
# Env: PGHOST, PGUSER, PGPASSWORD, PGDATABASE, BACKUP_DIR, KEEP, INTERVAL_HOURS.
set -eu

BACKUP_DIR="${BACKUP_DIR:-/backups}"
KEEP="${KEEP:-30}"
INTERVAL_HOURS="${INTERVAL_HOURS:-12}"
mkdir -p "$BACKUP_DIR"
# The app container (uid 1000) writes manual dumps and uploads here; this
# sidecar runs as root and would otherwise leave the volume root-owned.
chown 1000:1000 "$BACKUP_DIR" 2>/dev/null || true
chmod 0775 "$BACKUP_DIR" 2>/dev/null || true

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
  for src in covers thumbnails; do
    if [ -d "/$src" ]; then
      mkdir -p "$BACKUP_DIR/$src"
      if cp -au "/$src/." "$BACKUP_DIR/$src/" 2>/dev/null; then
        echo "[backup] $src mirror updated"
      else
        echo "[backup] $src mirror FAILED" >&2
      fi
    fi
  done
  sleep "$((INTERVAL_HOURS * 3600))"
done
