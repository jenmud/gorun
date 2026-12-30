#!/usr/bin/env bash
# Runs every starter (gorun.Starters) on a real server of each distribution named, in containers:
#   scripts/starters/test.sh ubuntu debian rocky fedora alpine arch
# Each task is written by gorun add, as a person would, then run twice: the first run must do the
# work and pass its verify, and the second must find nothing to do. Needs docker, Go and ssh-keygen.
# DOCKER_ARGS adds options to docker build and docker run.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
box=gorun-starters-$$
trap 'docker rm -f "$box" >/dev/null 2>&1 || true; rm -rf "$work"' EXIT
export GORUN_SKIP_NATS=1 GORUN_DB_PATH=$work/db GORUN_LOG_FILE=$work/log

(cd "$here/../.." && go build -o "$work/gorun" ./cmd)
ssh-keygen -q -t ed25519 -N '' -f "$work/key"
gorun() { (cd "$work" && ./gorun "$@"); }

try() {
	local distro=$1 port
	echo "== $distro"
	# shellcheck disable=SC2086 # DOCKER_ARGS is several words
	docker build -q ${DOCKER_ARGS:-} --target "$distro" -t "gorun-starters-$distro" "$here" >/dev/null
	docker rm -f "$box" >/dev/null 2>&1 || true
	# shellcheck disable=SC2086
	docker run -d --name "$box" --privileged --cgroupns=host -v /sys/fs/cgroup:/sys/fs/cgroup:rw \
		--tmpfs /run --tmpfs /run/lock -p 127.0.0.1::22 ${DOCKER_ARGS:-} "gorun-starters-$distro" /sbin/init >/dev/null
	docker exec -i "$box" sh -s "$(cat "$work/key.pub")" <<-'EOS'
		if command -v useradd >/dev/null; then useradd -m deploy; else adduser -D deploy; fi
		echo 'deploy:*' | chpasswd -e
		echo 'deploy ALL=(ALL) NOPASSWD: ALL' >/etc/sudoers.d/deploy
		chmod 440 /etc/sudoers.d/deploy
		mkdir -p /home/deploy/.ssh
		echo "$1" >/home/deploy/.ssh/authorized_keys
		chmod 700 /home/deploy/.ssh && chmod 600 /home/deploy/.ssh/authorized_keys
		chown -R deploy /home/deploy/.ssh
	EOS
	port=$(docker port "$box" 22 | head -1 | sed 's/.*://')

	cat >"$work/Gorunfile" <<-EOT
		title = "Starters on $distro"
		[servers.hosts.box]
		hostname = "127.0.0.1"
		[servers.hosts.box.ssh]
		username = "deploy"
		port = $port
		identityfile = "$work/key"
	EOT
	echo "hello from $distro" >"$work/app.conf"
	for _ in $(seq 30); do
		gorun doctor --plain >"$work/doctor" 2>&1 && break
		sleep 1
	done
	cat "$work/doctor"

	gorun add package:jq service:nginx user:bob folder:/srv/app/data file:src=app.conf,dst=/etc/app/app.conf >/dev/null
	local tasks=(jq nginx user-bob folder-data copy-app-conf)
	gorun run "${tasks[@]}" --plain -v || { echo "$distro: a starter failed" >&2; return 1; }

	# what the tasks say they did, seen from outside gorun
	docker exec "$box" sh -ec 'jq --version; id bob; stat -c "%U %a" /srv/app/data; stat -c "%U %a" /etc/app/app.conf; cat /etc/app/app.conf'

	gorun run "${tasks[@]}" --plain >"$work/again" || { cat "$work/again"; return 1; }
	cat "$work/again"
	if [ "$(grep -c unchanged "$work/again")" -lt "${#tasks[@]}" ]; then
		echo "$distro: a second run found something to do" >&2
		return 1
	fi
	# a change to the file is sent
	echo changed >>"$work/app.conf"
	gorun run copy-app-conf --plain
	docker exec "$box" grep -q changed /etc/app/app.conf
}

for distro in "$@"; do
	try "$distro"
done
echo "every starter works on: $*"
