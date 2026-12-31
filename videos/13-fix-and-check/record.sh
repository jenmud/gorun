#!/usr/bin/env bash
# Captures video 13 in $OUT (default: ./build/cap): a dry run, a step that fails and is tried again, the
# doctor's warnings about missing checks, and the regular check of a bundle.
#   GORUN_SRC=/path/to/gorun PW=/path/with/playwright-core ./record.sh
# gorun web serves record/Gorunfile, whose tasks only touch files under $work/state, under a made-up
# host and user name, in UTC. Needs Go, unshare, chromium and node with playwright-core.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
. "$here/../stop.sh"
src=${GORUN_SRC:-$here/../..}
out=${OUT:-$here/build/cap}; mkdir -p "$out"
work=/tmp/gorun-demo-13; rm -rf "$work"; mkdir -p "$work"; trap 'stop_ours "$work"; rm -rf "$work"' EXIT
(cd "$src" && go build -ldflags "-X main.version=${VERSION:-v0.77.0}" -o "$work/gorun" ./cmd)

# the doctor, before and after the tasks have a check and a verify
for s in before after; do
  mkdir -p "$work/$s"; cp "$here/steps/$s/Gorunfile" "$work/$s/"
  set +e; (cd "$work/$s" && GORUN_SKIP_NATS=1 GORUN_DB_PATH="$work/$s/h.db" "$work/gorun" doctor --no-ssh) > "$out/doctor-$s.txt" 2>&1 < /dev/null
  echo $? > "$out/doctor-$s.rc"; set -e
done

# web-1 and db-1 are done, web-2 lacks the last two steps, and web-3 lacks three and has a full disk
state=$work/state; mkdir -p "$state"/{web-1,web-2,web-3,db-1}
touch "$state"/{web-1,web-2,web-3,db-1}/packages "$state"/{web-1,web-2}/nginx "$state"/web-1/{site,enable} "$state/db-1/postgres" "$state/web-3/full"

# serve <port> <folder>: gorun web on its Gorunfile, seen as /home/dev/shop, with a history of its own
serve() {
  (unshare --map-root-user --uts --mount sh -c "hostname laptop && mount -t tmpfs tmpfs /home && mkdir -p /home/dev/shop && mount --bind '$2' /home/dev/shop && cd /home/dev/shop && exec env TZ=UTC HOME=/home/dev USER=dev LOGNAME=dev GORUN_ADMIN_PASSWORD=demo-password-admin GORUN_DB_PATH=/home/dev/shop/h.db GORUN_LOG_FILE=/home/dev/shop/g.log GORUN_NATS_CLIENT_URL=nats://127.0.0.1:$(($1 + 1)) GORUN_ADDRESS=127.0.0.1:$1 '$work/gorun' web" > "$2/srv.log" 2>&1 &)
  for _ in $(seq 40); do curl -fsS "http://127.0.0.1:$1/" >/dev/null 2>&1 && return; sleep 0.5; done
  cat "$2/srv.log"; return 1
}
port=$((20000 + RANDOM % 20000))
mkdir "$work/shop"; cp "$here/record/Gorunfile" "$work/shop/"
serve $port "$work/shop"
serve $((port + 3)) "$work/before"
cp "$here/capture.mjs" "$PW/capture-13.mjs"
(cd "$PW" && node capture-13.mjs "http://127.0.0.1:$port" "http://127.0.0.1:$((port + 3))" "$out" $((port + 2)) "$state")
rm -f "$PW/capture-13.mjs"
