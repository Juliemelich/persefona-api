#!/bin/sh
# Idempotently bootstraps a single-node Garage cluster for local dev:
# assigns the cluster layout, imports the dev-only access key from the
# environment, and creates + grants the buckets.
# Safe to re-run: every step first checks whether it already applies.
set -eu

: "${GARAGE_EXEC:=/usr/local/bin/garage}"
: "${GARAGE_ACCESS_KEY_ID:?GARAGE_ACCESS_KEY_ID must be set (see .env.example)}"
: "${GARAGE_SECRET_ACCESS_KEY:?GARAGE_SECRET_ACCESS_KEY must be set (see .env.example)}"
BUCKETS="${GARAGE_BUCKETS:-persefona}"

log() { echo "[garage-bootstrap] $*" >&2; }

log "waiting for garage to accept RPC connections..."
i=0
until $GARAGE_EXEC status >/dev/null 2>&1; do
  i=$((i + 1))
  if [ "$i" -ge 30 ]; then
    log "garage did not become reachable in time"
    exit 1
  fi
  sleep 1
done

if $GARAGE_EXEC status 2>&1 | grep -q "NO ROLE ASSIGNED"; then
  NODE_ID=$($GARAGE_EXEC status 2>&1 | awk '/^ID /{found=1; next} found && NF {print $1; exit}')
  log "assigning cluster layout to node $NODE_ID"
  $GARAGE_EXEC layout assign -z dc1 -c 1G "$NODE_ID" >&2
  VERSION=$($GARAGE_EXEC layout show 2>&1 | grep -oE 'layout apply --version [0-9]+' | grep -oE '[0-9]+$')
  $GARAGE_EXEC layout apply --version "$VERSION" >&2
else
  log "cluster layout already assigned, skipping"
fi

if $GARAGE_EXEC key info "$GARAGE_ACCESS_KEY_ID" >/dev/null 2>&1; then
  log "access key already exists, skipping import"
else
  log "importing access key"
  $GARAGE_EXEC key import "$GARAGE_ACCESS_KEY_ID" "$GARAGE_SECRET_ACCESS_KEY" --yes -n dev-key >/dev/null
fi

for bucket in $BUCKETS; do
  if $GARAGE_EXEC bucket info "$bucket" >/dev/null 2>&1; then
    log "bucket $bucket already exists, skipping create"
  else
    log "creating bucket $bucket"
    $GARAGE_EXEC bucket create "$bucket" >&2
  fi
  $GARAGE_EXEC bucket allow --read --write --owner "$bucket" --key "$GARAGE_ACCESS_KEY_ID" >&2
done

log "bootstrap complete"
