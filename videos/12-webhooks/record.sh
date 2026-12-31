#!/usr/bin/env bash
# Captures the web UI for video 12 in $OUT (default: ./build/cap), by driving gorun web with Playwright.
#   GORUN_SRC=/path/to/gorun PW=/path/with/playwright-core ./record.sh
# gorun web serves record/Gorunfile (a web fleet on local stand-ins that only sleep). capture.mjs
# adds a user, makes a token, calls it, adds an outbound webhook pointed at a small receiver it
# runs itself, and screenshots each step. Runs under a made-up host and user name, in UTC.
# Needs Go, unshare, chromium and node with playwright-core.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
. "$here/../stop.sh"
src=${GORUN_SRC:-$here/../..}
out=${OUT:-$here/build/cap}; mkdir -p "$out"
work=/tmp/gorun-demo-12; rm -rf "$work"; mkdir -p "$work"; trap 'stop_ours "$work"; rm -rf "$work"' EXIT
(cd "$src" && go build -ldflags "-X main.version=${VERSION:-v0.65.0}" -o "$work/gorun" ./cmd)
cp "$here/record/Gorunfile" "$work/Gorunfile"
port=$((20000 + RANDOM % 20000))
(cd "$work" && unshare --map-root-user --uts sh -c "hostname laptop && exec env TZ=UTC HOME=/home/dev USER=dev LOGNAME=dev GORUN_ADMIN_PASSWORD=demo-password-admin GORUN_DB_PATH='$work/h.db' GORUN_LOG_FILE='$work/g.log' GORUN_NATS_CLIENT_URL=nats://127.0.0.1:$((port + 1)) GORUN_ADDRESS=127.0.0.1:$port '$work/gorun' web" > "$work/srv.log" 2>&1 &)
for _ in $(seq 40); do curl -fsS "http://127.0.0.1:$port/" >/dev/null 2>&1 && break; sleep 0.5; done
cp "$here/capture.mjs" "$PW/capture-12.mjs"
(cd "$PW" && node capture-12.mjs "http://127.0.0.1:$port" "$out" $((port + 2)))
rm -f "$PW/capture-12.mjs"
