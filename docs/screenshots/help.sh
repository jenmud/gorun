#!/usr/bin/env bash
# Records the web UI Help page's screenshots and clips into cmd/web/static/help/ as WebP.
#   PW=/path/with/playwright-core docs/screenshots/help.sh
# Drives gorun -serve with Playwright against help/Gorunfile, whose servers only sleep on this
# machine, under a made-up host and user name and an Ubuntu os-release. Needs Go, unshare, chromium, node and ffmpeg (libwebp).
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
src=$(cd "$here/../.." && pwd)
out=$src/cmd/web/static/help
work=$(mktemp -d); trap 'pkill -f "$work/gorun" 2>/dev/null || true; rm -rf "$work"' EXIT
(cd "$src" && go build -o "$work/gorun" ./cmd)
port=$((20000 + RANDOM % 20000))
# a stand-in os-release, so the Doctor page shows a demo server and not this machine
printf 'PRETTY_NAME="Ubuntu 24.04.1 LTS"\nID=ubuntu\nID_LIKE=debian\n' > "$work/os-release"
(cd "$work" && unshare --map-root-user --uts --mount sh -c "mount --bind '$work/os-release' /etc/os-release && hostname laptop && exec env HOME=/home/dev USER=dev LOGNAME=dev GORUN_CACHE_DIR=$work/cache GORUN_DB_PATH='$work/h.db' GORUN_LOG_FILE='$work/g.log' GORUN_ADDRESS=127.0.0.1:$port '$work/gorun' -serve" > "$work/srv.log" 2>&1 &)
for _ in $(seq 40); do curl -fsS "http://127.0.0.1:$port/" >/dev/null 2>&1 && break; sleep 0.5; done
cp "$here/help.mjs" "$PW/help.mjs"
(cd "$PW" && node help.mjs "http://127.0.0.1:$port" "$work/cap" "$here/help/Gorunfile")

# stills: one frame each; clips: their screencast frames, each shown as long as it was on screen
rm -f "$out"/*.webp
for f in "$work"/cap/*.png; do
  ffmpeg -loglevel error -i "$f" -vf "scale=1100:-1:flags=lanczos" -c:v libwebp -quality 85 "$out/$(basename "${f%.png}").webp"
done
for f in "$work"/cap/*.txt; do
  ffmpeg -loglevel error -f concat -safe 0 -i "$f" -vf "fps=8,scale=1100:-1:flags=lanczos" -c:v libwebp_anim \
    -quality 80 -compression_level 6 -loop 0 "$out/$(basename "${f%.txt}").webp"
done
du -ch "$out"/*.webp | tail -1
