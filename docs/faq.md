# Questions people ask

Short answers, each with where to read more.

## Where can I learn gorun?

The website, [go-run.dev](https://go-run.dev), has an overview, these docs, tutorial videos at
[go-run.dev/videos](https://go-run.dev/videos) and a playground that loads a Gorunfile in your
browser and shows its plan and a simulated run. The source is at
[github.com/jenmud/gorun](https://github.com/jenmud/gorun). Start with the [tutorial](tutorial.md);
[the Gorunfile](gorunfile.md) covers every option. `gorun init --example` prints a starting Gorunfile that
documents every key.

## Why does the doctor warn that a task has no check or verify?

Without a `check`, gorun can't tell if the work is already done, so the task runs every time. Without
a `verify`, nothing confirms the change took. It is a warning: the task still runs. Add them, such
as `check = "command -v nginx"` and `verify = "nginx -v"`. For a task that should run every time, such
as a restart or a report, write `check = "false"`. If the command failing is all there is to
confirm, write `verify = "true"`. See [checks](gorunfile.md#checks-run-only-when-needed).

## How do I start a Gorunfile, and check it and my servers?

`gorun init` asks for your servers and how to log in, checks it can log in to each one, asks
which starting tasks you want (the
built-in task library: Docker, fail2ban, a firewall port, chrony and more, for Ubuntu and Debian,
RHEL, Rocky, Alma and Fedora, Alpine and Arch) and writes
the Gorunfile. `gorun doctor --no-ssh` checks the file for mistakes and risks, and
`gorun doctor` shows the lint errors and warnings, then checks that each server can be reached, has passwordless sudo, and has
disk space and a right clock. The web UI has the same: the Library under **Set up**, and both checks under **Check**. See
[running gorun](running.md#linting-and-the-doctor).

## A run failed. How do I find out why?

`gorun why` shows the newest failed run: what failed on which servers, the end of what
it printed, a likely fix for the common errors, what it held up, and the command that runs it
again. In the web UI, the failed step on **Live** shows the error and the same likely fix, and **Try again
from here** runs it and the steps after it that didn't finish. The run's page under **History** shows the fixes too, and **Run again on
the failed servers** runs only what didn't finish there. See
[why a run failed](running.md#why-a-run-failed) and [History](web.md#history).

## A run says a server has no tasks. What do I do?

Say what it should run: pick its **Tasks** on its form under **Set up → Servers** in the web UI, or give
it `tasks = ["nginx"]` in the Gorunfile. Or put it in a server group that has tasks, or tick tasks or a bundle
as well as the server on **Run**.

## Which distributions and releases does the task library support?

Ubuntu 22.04 and newer, Debian 12 and newer, RHEL, Rocky, AlmaLinux and Oracle Linux 8 and newer,
CentOS Stream 9 and newer, Fedora 40 and newer, Alpine 3.18 and newer, and Arch (rolling). `gorun
doctor` warns about a server on an older release, or on a distribution with no tasks in the
library, and the Doctor, Library and Help pages list the same. The tasks still run on older
releases in some cases, but a task can fail at its first step, such as `apt-get update` on an
end-of-life Ubuntu. See [running gorun](running.md#starting-a-gorunfile-and-the-task-library).

## My servers run different distributions. Do I need a task for each?

No. Give one task a part per distribution family, `[tasks.<name>.debian]`, `.redhat`, `.alpine`
and `.arch`, each with its own `cmd` (and `check`, `verify`, `sudo` and so on if they differ).
gorun reads each server's `/etc/os-release` and runs the part for its distribution, so one task
and one bundle cover the whole fleet. A distribution with no part runs the task's own `cmd`, or
fails before anything runs if there is none; `gorun doctor` warns first. Templates see
`{{.OS.ID}}`, `{{.OS.Version}}` and `{{.OS.Family}}` for differences between releases, and
`distro = "rocky"` on a server or group skips reading the file. The task library and `gorun init`
write their tasks this way. Gorunfiles without parts run exactly as before. See
[servers with different distributions](gorunfile.md#servers-with-different-distributions).

## What if gorun doesn't know which distribution a server runs?

A run reads `/etc/os-release` only when a task has per-distribution parts, so a server can go
unplaced. Before the assistant writes tasks, `gorun web` reads that file over SSH on any server
whose distribution it doesn't know yet, and keeps what it read, so it survives a restart. Doctor
and the **Get started** wizard's check keep it too. A server it still can't read, such as one
that is down, is named under the assistant's tasks, which then assume Ubuntu or Debian there. Set
`distro = "rocky"` on the server, or pick its **Distribution** when you add or edit it in
`gorun web`, to say it yourself.

## Why does my shell say "gorun: command not found" after installing it?

The install script puts gorun in `~/.local/bin`, and your shell doesn't look there yet. Add that
folder to your `PATH`, once, then carry on in the same terminal. In bash:

```bash
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc && export PATH="$HOME/.local/bin:$PATH"
```

In zsh, which a Mac uses, write `~/.zshrc` in place of `~/.bashrc`. The install script prints the
right line for your shell when it is needed.

## How do I install gorun?

```bash
curl -fsSL https://raw.githubusercontent.com/jenmud/gorun/master/scripts/install.sh | sh
```

It installs the latest release (`VERSION=v0.31.0` picks another), and `gorun version` says which
you have. Or download a binary from the [releases](https://github.com/jenmud/gorun/releases), or
build it with `go build -o gorun ./cmd`. Nothing is installed on the servers: gorun only needs SSH.
On Linux, the assistant's built-in model needs the libffi 8 library, which most distributions
have: install it with `apt install libffi8`, `dnf install libffi` or `apk add libffi`. gorun
v0.36.0 to v0.37.1 needed it just to start, and stopped with
`Error loading shared library libffi.so.8` without it.

## How do I run gorun in CI?

`gorun run --plain`: `gorun run` runs without the picker, and `--plain` prints plain log lines.
`--plain` is the default when stdout isn't a terminal, and `gorun run` is then required. The exit code is
non-zero when a task fails. See [running gorun](running.md).

## How do I send gorun's events to other systems?

Every run publishes its events as JSON to NATS, on the `gorun.events` topic (`GORUN_EVENT_TOPIC`),
at `GORUN_NATS_CLIENT_URL`; `GORUN_SKIP_NATS=1` turns it off. The instrumented build also sends
OpenTelemetry traces, metrics and logs to the `OTEL_*` endpoint you set. See
[integrations](integrations.md) and [recording runs](history.md).

## How do I start a run from a git push, CI or an alert, or get told in Slack or Teams when one fails?

Use webhooks, on the web UI's **Webhooks** page. **Add a token**, limited to the servers (and
stored Gorunfiles) it may run and tied to tasks, a bundle or a schedule, then call
`curl -X POST https://<gorun>/hooks/<token>`; a GitHub or GitLab webhook can post to that URL as
it is. **Add a webhook** to have gorun post to Slack, Discord, Microsoft Teams or any URL when a
run starts, fails, finishes or changes something, signed with HMAC-SHA256. See
[webhooks](integrations.md#webhooks).

## How do I know when a server is no longer set up as it should be?

Add `watch = true` to the bundles you care about, or turn on **Check regularly that servers still have
this** when you edit one under **Set up → Bundles**. `gorun web` then does a dry run of them every day at
07:00, or at the times you pick, on the servers that list them. It never changes a server. **Live** shows a line such as *web-2 needs 2
changes*, with a button to run them, and your webhooks get a message when something new needs a change. Only
tasks with a `check` can be judged. See [know when a server has changed](gorunfile.md#know-when-a-server-has-changed).

## Is the web UI safe to expose?

It has a login from its first start: `gorun web` prints a generated password for `admin`, and asks you
to choose your own when you sign in with it. To set that password yourself, start gorun with
`GORUN_ADMIN_PASSWORD`. Anyone can look and ask the assistant, but
running tasks and editing the Gorunfile need **Sign in**, and managing users and models needs an
admin. Users are kept in the history database with bcrypt-hashed passwords. Behind an auth proxy,
list its admin users in `GORUN_ADMINS` instead. It listens on all interfaces by default, and anyone
who can reach it can read every page: keep it
on a trusted network, or bind it with `GORUN_ADDRESS=127.0.0.1:8080` and use an SSH tunnel.
Serve it over HTTPS, usually through a proxy. See [signing in](web.md#signing-in).

## Who does a run started from the web UI, or a schedule, run as?

Starting a run from the web UI needs a signed-in user, and the run records them as its **Web
user**, shown first on the run in Live and History. Its user is the account `gorun web` runs
as. A scheduled run has no web user: its trigger is `schedule`, with the schedule's name. On the
servers every run's tasks run as the SSH user the Gorunfile gives each server, and as root with
`sudo = true`. See [signing in](web.md#signing-in).

## What is the admin password the first time I start gorun?

`gorun web` generates one and prints it where it starts, when nobody is an admin yet. In Docker, see it with
`docker logs gorun` (your container's name) or `docker compose logs`. Sign in as `admin` with it, then choose your
own. Lost it before choosing your own? Restart gorun and it prints a new one. To set the password yourself
instead, start gorun with `GORUN_ADMIN_PASSWORD`. See
[the first time you start gorun web](web.md#the-first-time-you-start-gorun-web).

## How do I reset a forgotten password?

Restart the web UI with a new `GORUN_ADMIN_PASSWORD` in its environment, sign in as `admin` with
it, and use **Set** on the Users page to give the user a new password; their old sessions end.
`GORUN_ADMIN_PASSWORD` is never stored, so a forgotten one is reset the same way: set a new value
and restart. Another admin can also set the password on the Users page, with no restart.

## How do I store a password, token or key?

Save it with `gorun secret set DB_PASSWORD`, or on the web UI's **Secrets** page. Then use it by name
in a task: `envvars = { DB_PASSWORD = "$DB_PASSWORD" }`, and `"$DB_PASSWORD"` in its command. It is kept
encrypted, never in the Gorunfile, and shows as `***` in output and history. Back up the key file,
`gorun-secret.key`, which is beside the history database. See
[passwords, tokens and keys](gorunfile.md#passwords-tokens-and-keys).

## Can gorun run in Docker?

Yes: the repository's Dockerfile builds an image that runs `gorun web` on port 8080. Keep
`/var/lib/gorun` in a volume; it holds the history database, the log, git include checkouts and the
Gorunfiles kept in the database. Releases are published as `ghcr.io/jenmud/gorun:latest`, and
`ghcr.io/jenmud/gorun:llm` is a larger image with the assistant's model built in, so it works
offline (`make docker` builds it locally); given an NVIDIA GPU (`--gpus all`), it runs the model
there. The container runs as the `gorun` user, so a folder you mount for its data must be
writable by it. See [running in Docker](web.md#running-in-docker).

## How does gorun connect to servers?

Over SSH, with a server's `ssh` table (or one of its groups'): `username`, `port` and
`identityfile`. Anything missing is found as `ssh` finds it: your SSH config, then your own user name,
ssh-agent and the usual keys in `~/.ssh`. So when `ssh` to a server works without a password, its
hostname and `username` are enough. A server with no `ssh` table is a
local one: only tasks marked `local = true` run there, on the machine gorun runs on. See
[servers](gorunfile.md#servers).

## My SSH key has a passphrase. How do I use it with gorun?

Through ssh-agent: run `ssh-add ~/.ssh/id_ed25519`, type the passphrase once, and start gorun from the
same terminal. gorun doesn't ask for passphrases itself. In Docker or a service, where there is no
agent, use a key without one. See
[how gorun finds your login](gorunfile.md#how-gorun-finds-your-login).

## gorun says "unable to authenticate". What do I do?

The server refused the login. The error lists the user and the keys gorun tried, and `gorun doctor`
says how to fix it. Usually the `username` is missing or wrong, the key isn't on the server yet
(`ssh-copy-id deploy@10.0.0.11` puts it there), or the key has a passphrase and isn't in ssh-agent.

## How do I share one SSH login between servers?

Put it on a server group and have each server join the group:

```toml
[server_groups.web.ssh]
username = "deploy"
identityfile = "~/.ssh/id_ed25519"

[servers.hosts.web-1]
hostname = "10.0.0.11"
groups = ["web"]
```

A server's own `ssh` settings win over the group's, one by one, so a server on another port sets
only `port`. In the web UI, use **Add a server group** on Set up → Servers, then the group's name in
a server's **groups**. See [share one SSH login](gorunfile.md#share-one-ssh-login).

## My command has `{{` in it and gorun breaks it

Set `raw = true` on the task. Its command, check, verify and copies are then used exactly as
written, so `docker ps --format '{{.Names}}'` isn't read as a template.

## Where should I keep my Gorunfile?

In `gorun web`'s database, the main way: start `gorun web` without a Gorunfile and it keeps
them in its history database (SQLite, Postgres or MySQL), every save a version, shared by every
gorun on the same database. Keep one as a file when you run it from a terminal, a script or CI
(`gorun run`), or want it in git next to its scripts; `gorun web` in its folder serves that
file too. Import a file in Set up → Settings to move it into the database, or a zip, such as a
repository downloaded from GitHub, with the scripts and files its tasks use; export a zip to take
one out. See [the web UI](web.md).

## Can gorun keep more than one Gorunfile?

Yes, `gorun web` started without a Gorunfile keeps several in its database, and the Gorunfiles
page switches between them. One can share another's tasks with `include = ["stored::base"]`. See
[the web UI](web.md).

## Can gorun keep its history in Postgres or MySQL?

Yes. Set `GORUN_DB_PATH` to a URL instead of a file:
`GORUN_DB_PATH=postgres://gorun:secret@db:5432/gorun` or `mysql://gorun:secret@db:3306/gorun`. The
database must exist; gorun creates and migrates its tables on start. Every gorun pointed at it,
laptops, CI and the web UI, then shares one history. SQLite (`~/.gorun/gorun.db`) stays the default.
See [storage](storage.md).

## What does the assistant do, and which model is it?

The Assistant tab in `gorun web` explains failed runs, summarises runs, answers questions and
writes tasks and schedules. It is experimental. By default it runs gorun's own fine-tune of Qwen3
4B Instruct (Apache 2.0) on this machine, downloaded on the first question. `GORUN_LLM_MODEL`
points at another GGUF file or URL, and `GORUN_LLM_URL` at a server such as Ollama, or at
`https://api.anthropic.com` for Claude. The Assistant
page's Models panel also downloads GGUF models from Hugging Face and switches between them. See
[the assistant](web.md#assistant).

## The assistant says the prompt is too long for the model

The built-in model holds 16384 tokens at once: your chat, the Gorunfile and runs it is sent, and
its reply. A long chat turns its older messages into short notes as it goes, keeping your
questions as you asked them, so it keeps going and remembers what you told it; a single question
that still doesn't fit, such as one about a very big Gorunfile, says so. Raise `GORUN_LLM_CONTEXT` in `gorun web`'s
environment, such as `GORUN_LLM_CONTEXT=32768`, and restart it. Each token takes about 150 KB of
memory, on the GPU when the model runs there, so 32768 needs about 5 GB more than the model. Or
start a new conversation.

## Can I help train the assistant?

Yes. An admin turns on capture on the Assistant page's **Training data** page, or sets
`GORUN_ASSISTANT_CAPTURE=1`: every answer is then kept in the history database with its prompt,
whether its tasks loaded, were saved and ran, and the 👍 or 👎 it got. **Export JSONL** downloads
them, with addresses and keys replaced, for `training/`. Nothing is sent anywhere by gorun. See
[training data](web.md#training-data).

## A run shows as running but I know it stopped. How do I stop it?

Press **Mark stopped** beside it on the web UI's History page, or **Mark as stopped** on the run's
page. It shows as **stopped · stale**, is saved as failed, and the assistant is told it stopped
reporting and was marked by hand, so it isn't read as a task failing. It can then be deleted.
Without marking, a run that sends no event for an hour shows as **stopped reporting** and can be
deleted too. A run still going in a terminal stops with Ctrl+C; one started from the Live page,
with **Stop**. See [the web UI](web.md#history).
