#!/usr/bin/env bash
# Records the web UI Help page's screenshots and clips into cmd/web/static/help/ as WebP.
#   PW=/path/with/playwright-core [VERSION=vX.Y.Z] docs/screenshots/help.sh
# Drives gorun web with Playwright against help/Gorunfile, whose servers only sleep on this
# machine, under a made-up host and user name and an Ubuntu os-release. Needs Go, unshare, chromium, node and ffmpeg (libwebp).
# With sshd installed, the Get started clip (setup.webp) adds this machine over SSH on a spare port:
# sshd logs in as SETUP_SSH_USER (default: you; another user needs this run as root). Without
# sshd, setup.webp is left as it is.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
src=$(cd "$here/../.." && pwd)
out=$src/cmd/web/static/help
work=$(mktemp -d); trap 'pkill -f "$work/gorun" 2>/dev/null || true; rm -rf "$work"' EXIT
# VERSION=v1.2.3 shows that version in the captures, as a release build would
(cd "$src" && go build ${VERSION:+-ldflags "-X main.version=$VERSION"} -o "$work/gorun" ./cmd)
port=$((20000 + RANDOM % 20000))
# a stand-in os-release, so the Doctor page shows a demo server and not this machine
printf 'PRETTY_NAME="Ubuntu 24.04.1 LTS"\nID=ubuntu\nVERSION_ID="24.04"\nID_LIKE=debian\n' > "$work/os-release"
# an SSH server for Get started, with a key gorun finds as ~/.ssh/id_ed25519 (a tmpfs /home/dev)
mkdir -p "$work/ssh"
setup_ssh=
if sshd=$(command -v sshd || ls /usr/sbin/sshd 2>/dev/null); then
  ssh-keygen -q -t ed25519 -N '' -f "$work/ssh/host" && ssh-keygen -q -t ed25519 -N '' -C dev@laptop -f "$work/ssh/id_ed25519"
  cp "$work/ssh/id_ed25519.pub" "$work/ssh/authorized_keys"; chmod 644 "$work/ssh/authorized_keys"
  chmod a+x "$work" "$work/ssh" # sshd reads authorized_keys as that user
  sport=$((port + 1))
  "$sshd" -D -e -p "$sport" -h "$work/ssh/host" -o ListenAddress=127.0.0.1 -o StrictModes=no -o UsePAM=no \
    -o AuthorizedKeysFile="$work/ssh/authorized_keys" -o PidFile=none > "$work/sshd.log" 2>&1 &
  sshd_pid=$!
  trap 'kill $sshd_pid 2>/dev/null; pkill -f "$work/gorun" 2>/dev/null || true; rm -rf "$work"' EXIT
  setup_ssh=127.0.0.1:$sport
fi
(cd "$work" && unshare --map-root-user --uts --mount sh -c "mount --bind '$work/os-release' /etc/os-release && mount -t tmpfs tmpfs /home && mkdir -p /home/dev/.ssh && cp '$work/ssh/'id_ed25519* /home/dev/.ssh/ 2>/dev/null; hostname laptop && exec env HOME=/home/dev USER=dev LOGNAME=dev GORUN_ADMIN_PASSWORD=demo-password-admin GORUN_CACHE_DIR=$work/cache GORUN_DB_PATH='$work/h.db' GORUN_LOG_FILE='$work/g.log' GORUN_ADDRESS=127.0.0.1:$port '$work/gorun' web" > "$work/srv.log" 2>&1 &)
for _ in $(seq 40); do curl -fsS "http://127.0.0.1:$port/" >/dev/null 2>&1 && break; sleep 0.5; done
cp "$here/help.mjs" "$PW/help.mjs"
(cd "$PW" && SETUP_SSH=$setup_ssh SETUP_SSH_USER=${SETUP_SSH_USER:-$(id -un)} node help.mjs "http://127.0.0.1:$port" "$work/cap" "$here/help/Gorunfile")

# stills: one frame each; clips: their screencast frames, each shown as long as it was on screen
for f in "$work"/cap/*.png; do
  ffmpeg -y -loglevel error -i "$f" -vf "scale=1100:-1:flags=lanczos" -c:v libwebp -quality 85 "$out/$(basename "${f%.png}").webp"
done
for f in "$work"/cap/*.txt; do
  ffmpeg -y -loglevel error -f concat -safe 0 -i "$f" -vf "fps=8,scale=1100:-1:flags=lanczos" -c:v libwebp_anim \
    -quality 80 -compression_level 6 -loop 0 "$out/$(basename "${f%.txt}").webp"
done
# on a phone: three screens side by side
ffmpeg -y -loglevel error -i "$work/cap/phone/1.png" -i "$work/cap/phone/2.png" -i "$work/cap/phone/3.png" \
  -filter_complex "[0][1][2]hstack=inputs=3,pad=iw+0:ih:0:0,scale=1100:-1:flags=lanczos" -c:v libwebp -quality 85 "$out/phone.webp"
du -ch "$out"/*.webp | tail -1
