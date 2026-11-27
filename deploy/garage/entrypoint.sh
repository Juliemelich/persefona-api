#!/bin/sh
# Starts the Garage server in the background, waits for it, runs the
# idempotent bootstrap (cluster layout, dev access key, buckets) against it
# via the local CLI, then waits on the server so it stays the container's
# foreground process.
set -eu

/usr/local/bin/garage server &
SERVER_PID=$!
trap 'kill -TERM "$SERVER_PID" 2>/dev/null' TERM INT

/usr/local/bin/garage-bootstrap.sh

wait "$SERVER_PID"
