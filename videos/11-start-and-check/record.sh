#!/usr/bin/env bash
# Captures video 11 in $OUT (default: ./build/cap): starting a Gorunfile with -init and the task library,
# a mixed fleet with a part per distribution, lint and doctor. Everything really runs, as a made-up user
# on a made-up host, on demo/Gorunfile's local stand-ins that only echo. The web pages come from
# gorun -serve on the same files.
#   PW=/path/with/playwright-core ./record.sh
# Needs Go, unshare, chromium and node with playwright-core.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
src=$here/../..
out=${OUT:-$here/build/cap}; mkdir -p "$out"
work=$(mktemp -d); web=$work/web; mkdir -p "$web" "$work/bin"
trap 'pkill -x gorun 2>/dev/null || true; rm -rf "$work"' EXIT
(cd "$src" && go build -ldflags "-X main.version=${VERSION:-v0.57.0}" -o "$work/bin/gorun" ./cmd)
cp "$here/demo/Gorunfile" "$web/"; mkdir -p "$web/prod"
# an Ubuntu os-release, so facts and doctor describe a demo machine, not this one
printf 'PRETTY_NAME="Ubuntu 24.04.1 LTS"\nNAME="Ubuntu"\nID=ubuntu\nID_LIKE=debian\nVERSION_ID="24.04"\n' > "$work/os-release"

# as_dev <program> <args>: as dev on laptop, in /home/dev/deploys, and the process is called gorun
as_dev() {
  WEB=$web OSR=$work/os-release unshare --map-root-user --uts --mount bash -c '
    hostname laptop
    printf "dev:x:0:0::/home/dev:/bin/bash\n" > /tmp/passwd.dev && mount --bind /tmp/passwd.dev /etc/passwd
    mount --bind "$OSR" /etc/os-release
    mount -t tmpfs tmpfs /home && mkdir -p /home/dev/deploys && mount --bind "$WEB" /home/dev/deploys
    cd /home/dev/deploys && export HOME=/home/dev USER=dev LOGNAME=dev GORUN_DB_PATH=/home/dev/deploys/h.db GORUN_LOG_FILE=/home/dev/deploys/gorun.log
    [ -n "$KEEP_NATS" ] || export GORUN_SKIP_NATS=1
    exec -a gorun "$@"' _ "$@"
}
G=$work/bin/gorun
# its own NATS address, so a gorun -serve already running here doesn't get the demo's runs
export GORUN_NATS_CLIENT_URL=nats://127.0.0.1:$((20000 + RANDOM % 20000))
# cap <name> <args...>: the output goes to <name>.txt and the exit code to <name>.rc
cap() { local n=$1; shift; set +e; "$@" > "$out/$n.txt" 2>&1 < /dev/null; echo $? > "$out/$n.rc"; set -e; }

# a new Gorunfile, with tasks from the library, written for every distribution
cap init as_dev "$G" -init prod/Gorunfile -hosts 'web1=10.0.0.5,app1=10.0.0.6,cache1=10.0.0.7' -user deploy \
  -add service:pkg=nginx,svc=nginx,name=nginx -add fail2ban -add facts
cp "$web/prod/Gorunfile" "$out/init-Gorunfile.toml"
cap library as_dev "$G" -library
cap add as_dev "$G" prod/Gorunfile -add firewall-port:port=443
cp "$web/prod/Gorunfile" "$out/added-Gorunfile.toml"

# lint: the new file, with a task that pipes a download into a shell added by hand
cat >> "$web/prod/Gorunfile" <<'T'

[tasks.uv]
description = "Install uv"
cmd = "curl -LsSf https://astral.sh/uv/install.sh | sh"
T
cap lint as_dev "$G" prod/Gorunfile -lint

# the mixed fleet: each server runs its own part; facts reports each one
cap list as_dev "$G" Gorunfile --list-tasks --plain
cap run as_dev "$G" Gorunfile -r --plain -v
# the stand-ins all really run Ubuntu, so doctor checks the one that says so
cap doctor as_dev "$G" Gorunfile -doctor -server web-1

# the wizard in a terminal, in a network namespace with no route out: each server's check fails
# with its fix, and the person goes on. script gives it a terminal; the answers are put back after
# their prompts, since a terminal shows typed input where the program can't order it.
printf 'Shop\nweb1=10.0.0.5, app1=10.0.0.6\ndeploy\n\ng\n\n' > "$work/answers"
set +e
WEB=$web unshare --map-root-user --uts --mount --net bash -c '
  hostname laptop
  mount -t tmpfs tmpfs /home && mkdir -p /home/dev/deploys && mount --bind "$WEB" /home/dev/deploys
  cd /home/dev/deploys && export HOME=/home/dev USER=dev LOGNAME=dev GORUN_SKIP_NATS=1 GORUN_DB_PATH=/home/dev/deploys/h.db GORUN_LOG_FILE=/home/dev/deploys/gorun.log
  script -qec "$0 -init wizard/Gorunfile" /dev/null' "$G" < "$work/answers" > "$work/wizard.raw" 2>&1
echo $? > "$out/wizard.rc"
set -e
python3 - "$work/wizard.raw" "$out/wizard.txt" <<'PY'
import re, sys
text = open(sys.argv[1]).read().replace("\r", "")
text = text[text.index("What is this"):]
answers = ["Shop", "web1=10.0.0.5, app1=10.0.0.6", "deploy", "", "g", ""]
pos = 0
for a in answers:
    m = re.compile(r"(\]|separated by commas|config\)|keys\)|none\)): ").search(text, pos)
    text = text[:m.end()] + a + "\n" + text[m.end():]
    pos = m.end() + len(a) + 1
open(sys.argv[2], "w").write(text)
PY

# a failed run and -why: apt-get here is a stand-in that meets the dpkg lock, as on a new server
mkdir -p "$work/fakebin" "$web/why"
printf '#!/bin/sh\necho "E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 812 (unattended-upgr)" >&2\nexit 100\n' > "$work/fakebin/apt-get"
chmod +x "$work/fakebin/apt-get"
cp "$here/demo/why.toml" "$web/why/Gorunfile"
PATH=$work/fakebin:$PATH cap why-run as_dev "$G" why/Gorunfile -r --plain
cap why as_dev "$G" why/Gorunfile -why

# the guided New Gorunfile form, as the Help page recorded it
ffmpeg -loglevel error -y -i "$src/cmd/web/static/help/init.webp" "$out/web-init.png"

# the same in the web UI
port=$((20000 + RANDOM % 20000))
(KEEP_NATS=1 GORUN_ADDRESS=127.0.0.1:$port as_dev "$G" -serve Gorunfile > "$work/serve.log" 2>&1 &)
for _ in $(seq 60); do curl -fsS "http://127.0.0.1:$port/" >/dev/null 2>&1 && break; sleep 0.5; done
cp "$here/capture.mjs" "$PW/capture-11.mjs"; (cd "$PW" && node capture-11.mjs "http://127.0.0.1:$port" "$out")
