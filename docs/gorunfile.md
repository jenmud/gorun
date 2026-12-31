# The Gorunfile

A Gorunfile is a TOML file that says **what to run** (tasks) and **where to run it** (servers).
New to gorun? Start with the [tutorial](tutorial.md). This page explains every option; the
[reference](reference.md#gorunfile-keys) lists them all in one table.

**Contents**

- [The shape of a Gorunfile](#the-shape-of-a-gorunfile)
- [Tasks](#tasks)
  - [Commands](#commands) · [Templates](#templates) · [Task variables](#task-variables) · [Copying files](#copying-files) · [Dependencies](#dependencies)
  - [Environment variables and secrets](#environment-variables-and-secrets) · [Timeouts](#timeouts) · [Retries](#retries) · [Checks: run only when needed](#checks-run-only-when-needed) · [Descriptions and rerun safety](#descriptions-and-rerun-safety) · [Local-only tasks](#local-only-tasks)
- [Servers](#servers)
  - [SSH or local](#ssh-or-local) · [Choosing a server's tasks](#choosing-a-servers-tasks) · [Server variables](#server-variables)
- [Bundles](#bundles)
- [Server groups and tags](#server-groups-and-tags)
  - [Share one SSH login](#share-one-ssh-login)
- [Splitting a large Gorunfile](#splitting-a-large-gorunfile)
- [How settings combine](#how-settings-combine)
- [Parallelism](#parallelism)
- [Paths and mistakes](#paths-and-mistakes)
- [Appendix: keys by section](#appendix-keys-by-section)

## The shape of a Gorunfile

```toml
title = "Provision app servers"      # shown in the picker, the live view and the history

[tasks.timezone]                      # TASKS: what can run, each defined once
cmd = "timedatectl set-timezone UTC"
sudo = true

[bundles.baseline]                    # BUNDLES: a name for a list of tasks (optional)
tasks = ["timezone"]

[server_groups.prod]                  # SERVER GROUPS: settings shared by servers (optional)
tags = ["prod"]
    [server_groups.prod.ssh]
    username = "deploy"
    identityfile = "~/.ssh/id_ed25519"

[servers]                             # SERVERS: what every server runs...
tasks = ["@baseline"]

[servers.hosts.web-01]                # ...and the servers themselves
hostname = "web-01.example.com"
groups = ["prod"]
```

The config calls each server a *host* (`[servers.hosts.<name>]`); the flags and these docs say
*server*. They mean the same thing.

`gorun init --example` prints a starting Gorunfile that runs as-is and documents every option in comments.
[`recipes/Gorunfile`](../recipes/Gorunfile) and the [tutorial's file](tutorial/Gorunfile) are
complete examples.

## Tasks

### Commands

A task has **one** command source:

| Key | Runs |
|---|---|
| `cmd` | a shell command |
| `cmd_file` | a local script, sent to the server |

Both are [templates](#templates), filled in for each server.

```toml
[tasks.packages]
cmd_file = "./scripts/packages.sh"
sudo = true
```

- **`sudo = true`** runs the command with `sudo -n`, so the login user needs passwordless sudo.
- **`shell`** sets the shell for local servers (default `sh -c`). Over SSH the command runs in the
  remote login shell, or `sh -c` with sudo.
- A task can also have only [copies](#copying-files) and no command.

### Templates

Every setting is a template, filled in for each server before the run starts: a task's `cmd`
(and the script in its `cmd_file`), `check`, `verify`, `envvars` and `vars`, a copy's `dst`,
`dir` and `content`, and the `vars` and `envvars` of the whole file, server groups, bundles and
servers. Templates are [Go templates](https://pkg.go.dev/text/template) that see the server they
run on:

| Template | Gives |
|---|---|
| `{{.Name}}` | the server's name (`web-01`) |
| `{{.Hostname}}` | its address (`web-01.example.com`) |
| `{{.SSH.Port}}` | its SSH port |
| `{{.Tags}}` | its tags, e.g. `{{range .Tags}}{{.}} {{end}}` |
| `{{index .EnvVars "REGION"}}` | one of its [env vars](#environment-variables-and-secrets), including its groups' |
| `{{.Server.Vars.port}}` | one of its [server variables](#server-variables) |
| `{{.Vars}}` / `{{.vars}}` | the task's own [variables](#task-variables), e.g. `{{.vars.port}}` |

```toml
[tasks.greet]
cmd = "echo 'hello from {{.Name}} on {{.Hostname}}'"
```

Text without `{{` is used exactly as written, so most settings never notice. A copied file is
the exception: it is sent as it is (it may be a binary, an archive or another tool's template)
unless the copy says `render = true`; see [copying files](#copying-files).

**`raw = true`** turns templating off, for text that has `{{` of its own:

| Where | Keeps exactly as written |
|---|---|
| a task | its command, `cmd_file` script, check, verify, envvars, vars and copies |
| a copy | its `dst`, `dir` and `content` |
| a server, a server group | its own `vars` and `envvars` |
| a bundle | its `vars` |
| the top of the file | the global `vars` and `envvars` |

```toml
[tasks.containers]
cmd = "docker ps --format '{{.Names}}'"
raw = true
```

**What each template sees.** A server's vars and envvars are filled in first, layer by layer:
the global ones, then each group's, then the server's own. Each layer sees the server's fields
(name, hostname, tags, groups, SSH settings) and the vars of the layers below it, already filled
in; envvars see all the vars. A task's vars then see the server and its vars and envvars, and the
rest of the task sees all of that plus the task's vars. Values in the same layer can't refer to
each other.

> **Upgrading from v0.19:** the `_template` keys are gone. Write `cmd`, `cmd_file`, `check`,
> `verify`, `envvars` and a copy's `dst`, and a copy's `src_template = "x"` as `src = "x"` with
> `render = true`. A Gorunfile that still uses one stops at load and says what to write instead.

### Task variables

A task can carry its own data in `[tasks.<name>.vars]` (or inline as `vars = { ... }`), which its
templates read as `{{.vars}}` or `{{.Vars}}`. A value can be a string, a number, a boolean, a
nested table or a list of tables, so a template can loop over a structure:

```toml
[tasks.caddyfile]
cmd = "cp /tmp/myapp.Caddyfile /opt/myapp/Caddyfile"
sudo = true
[[tasks.caddyfile.copy]]
src = "./templates/Caddyfile.tmpl"
render = true                         # fill the file in for each server
dst = "/tmp/myapp.Caddyfile"

[tasks.caddyfile.vars]
port = 8080

[[tasks.caddyfile.vars.redirects]]
from = "/docs"
to = "https://docs.example.com"
```

`templates/Caddyfile.tmpl`:

```
{{.Hostname}} {
	reverse_proxy app:{{.vars.port}}
{{- range .vars.redirects}}
	redir {{.from}} {{.to}}
{{- end}}
}
```

Inside a `range`, `.` is the item being looped over and `$` is still the whole template data, so
`{{$.vars.port}}` reaches the port from inside the loop.

`vars` belong to the task and reach that task's templates only; the command's environment gets
one only through `envvars` (`envvars = { PORT = "{{ .vars.port }}" }`). A task's vars are
templates too, filled in with the server's data, so a value can differ per server
(`dir = "/srv/{{ .Name }}"`). For a value the command needs, a secret, or anything that differs per
server or group, use [envvars](#environment-variables-and-secrets) and read it in a template with
`{{index .EnvVars "NAME"}}`.

**Server vars.** Templates can also read data that belongs to the host rather than the task. Put it
in `vars` on the global config, a server group, a server, or a bundle, and read it as
`{{.Server.Vars.KEY}}`:

```toml
[servers.hosts.web-01]
vars = { port = 8080 }
```

```
{{.Hostname}} listens on {{.Server.Vars.port}}
```

These layers merge the same way [envvars](#environment-variables-and-secrets) do — global, then
each group, then the bundle, then the host, later ones winning — and a task's own `vars`
(`{{.vars}}`) stay separate, so the two never clash. Use server vars for host-specific template
data; use task vars for data that belongs to the task and is the same everywhere it runs.

### Copying files

Add one or more `copy` tables to a task. Copies run **before** the command.

```toml
[tasks.nginx-config]
cmd = "mv /tmp/site.conf /etc/nginx/conf.d/site.conf && nginx -s reload"
sudo = true
[[tasks.nginx-config.copy]]
src = "./templates/site.conf.tmpl"
render = true                                 # filled in for each server
dst = "/tmp/site.conf"
```

| Source | Copies |
|---|---|
| `src` | a local file, or a directory (recursively, like `scp -r`), as it is |
| `src` with `render = true` | a file, filled in as a [template](#templates) for each server |
| `content` | inline text, a template |

| Target | Means |
|---|---|
| `dst` | the target path, a template: `"{{ .Server.Vars.config }}/app.conf"` |
| `dir` | a target directory, keeping the file's name (with `src` only) |

`raw = true` on a copy keeps its `dst`, `dir` and `content` exactly as written.

Good to know:

- **Copies don't use sudo.** They run as the login user, so copy to somewhere writable like
  `/tmp` and move the file into place in the command. The exception is the owner and mode step
  below.
- Files overwrite what's there. Content and templates are written with mode `0644`, and a file or
  folder copy keeps its local permissions, unless the copy sets `mode`.
- **Mode, owner and group.** `mode` is octal (`0644`) and applies to the copied file, or to each
  file in a copied folder. `owner` and `group` are set with `chown`, so they need root: put
  `sudo = true` on the task to run the change under `sudo -n`. Without `sudo`, the change runs as
  the login user, and it fails unless that user may give the file away. These are set after the
  copy, and a folder's `owner` and `group` cover the whole tree.
- `check_copies = true` also compares the target's mode, owner and group, so a changed mode alone
  is copied again. On a server, the check reads them with `ls -ld`, which works on Linux and macOS.
  Names are compared, not numeric IDs.
- A copy creates the folders it needs on the server, as the login user. A directory copy leaves
  other files in the target alone and follows symlinks.
- Files from `src` are streamed, so a multi-gigabyte release is fine. Rendered files and
  `content` are built in memory, which suits configs and scripts.
- Stopping a run (Ctrl-C, **Stop** in the web UI, or a task's `timeout`) stops a copy part way.

#### Upload progress

A `src` copy, of a file or a whole directory, shows how far it has got while it runs: the
percentage, the bytes sent and the upload rate. A directory counts every file in it.

```toml
[tasks.upload-release]
description = "Upload the release"
[[tasks.upload-release.copy]]
src = "build/release.tar.gz"      # 1 GB
dst = "/srv/app/releases/v2.4.0/release.tar.gz"
```

The terminal shows a bar on the server's line, and on the task's row in the verbose view:

![The gorun TUI uploading a 1 GB release to three servers](screenshot-upload.png)

![The verbose view: each server's upload-release row has its own bar](screenshot-upload-verbose.png)

`gorun web` shows a bar under the running task, and the upload on a closed server's line:

![The web dashboard uploading the release](screenshot-web-upload.png)

With `--plain` (CI logs), gorun prints a line as a large copy starts, about every 10%, and when it
is done:

```
web-1: upload-release sending release.tar.gz (1.0 GB)
web-1: upload-release sending release.tar.gz 10% (104.2 MB / 1.0 GB · 59.8 MB/s)
...
web-1: upload-release sent release.tar.gz (1.0 GB in 17.1s, 59.9 MB/s)
```

The progress is what has been sent over the SSH connection. SSH only lets a few megabytes be in
flight before the server reads them, so on a slow link the bar moves at the speed the server is
receiving. A copy is done only once the server has confirmed every byte. Copies of `content` and
rendered files are small and show no progress.

Programs using the library get the same progress as a
[`CopyProgressEvent`](history.md#copyprogressevent-copy_progress).

### Dependencies

```toml
[tasks.timezone]
cmd = "timedatectl set-timezone UTC"
depends_on = ["packages"]
```

A task's `depends_on` tasks always run first, once, **even if the server doesn't list them**.
Cycles are reported before anything runs. A `depends_on` that names a task no file defines is an
error when the Gorunfile loads, even if nothing runs that task, and the message says which file
(or which git include) the task came from.

### Environment variables and secrets

`envvars` are exported to the task's command, on local and SSH servers alike, also under sudo.
They can be set globally, on a [group](#server-groups-and-tags), on a server, or on a task. The
more specific one wins: task, then server, then its groups, then global. Keys are upper-cased.

```toml
envvars = { APP_ENV = "production" }   # every task

[tasks.deploy]
cmd = 'echo "deploying to $APP_ENV"'
envvars = { LOG_FORMAT = "json" }       # just this task
```

#### Passwords, tokens and keys

Never write one in the Gorunfile. Save it once in gorun, then use it by name.

**1. Save it**, on the web UI's [Secrets](web.md#secrets) page or in a terminal. gorun asks for the
value and doesn't show it as you type:

```bash
gorun secret set REGISTRY_TOKEN
```

**2. Use it** in a task's `envvars` as `$NAME`, and read that variable in the command:

```toml
[tasks.registry-login]
cmd = 'printf %s "$TOKEN" | docker login -u me --password-stdin'
envvars = { TOKEN = "$REGISTRY_TOKEN" }
```

The `envvars` line is required: a task sees only the secrets it names there. The two names may be the
same (`TOKEN = "$TOKEN"`).

A name is letters, digits and `_`, and a value is 4 characters to 32 KB. A file, such as a private
key, can be saved too, and written on the server with its lines intact:

```bash
gorun secret set DEPLOY_KEY < ~/.ssh/deploy_key
```

```toml
[tasks.deploy-key]
cmd = """umask 077; printf '%s\\n' "$DEPLOY_KEY" > ~/.ssh/deploy_key"""
envvars = { DEPLOY_KEY = "$DEPLOY_KEY" }
```

**How it is kept.** Secrets are encrypted (AES-256-GCM) in the [history database](storage.md). The key
is a file of its own, `gorun-secret.key`, which gorun makes beside the SQLite database (normally in
`~/.gorun`) when it first needs one. **Back that file up:** without it the secrets can't be read, and
have to be saved again. gorun never shows a saved value: replace it if you have lost it. See
[the key](storage.md#the-key-for-saved-secrets).

**Where values are hidden.** gorun writes `***` in place of a secret's value in what a task prints,
its command, the logs, the history, webhooks and events, so also in the runs the assistant reads. It
hides the usual rewritings too (quoted, in a URL, in JSON, base64), and the value of any `envvars` key
that sounds secret, such as `DB_PASSWORD`. This stops accidents. It can't stop someone who may edit
and run tasks from sending a secret somewhere, or printing it in a form gorun doesn't know.

**From gorun's environment instead.** A name that isn't saved is looked up in gorun's own environment,
including a `.env` file in the directory you run gorun from. That suits CI, which has its own secrets.
A saved secret wins over a variable with the same name.

- Use `$$` for a literal `$`.
- A name found in neither place becomes an empty string. `gorun doctor` warns about it, and a task
  that fails with one says which was empty.
- Values are [templates](#templates), filled in for each server first, then `$VAR` expands, so a
  secret's value is never read as a template:

  ```toml
  [tasks.compose-up]
  cmd = 'docker compose -f "$COMPOSE_FILE" up -d'
  envvars = { COMPOSE_FILE = "{{ .Server.Vars.config }}/docker-compose.yml" }
  ```
- Values are sent to the task over stdin, so they don't appear in the server's process list.

### Timeouts

Every task has a timeout of **30 minutes** unless it sets `timeout` (`90s`, `10m`, `2h`, ...):

```toml
[tasks.migrate]
cmd = "docker compose run --rm migrate"
timeout = "45m"
```

- It covers the task's copies and its command.
- A timed-out task fails with exit code **124** (like `timeout(1)`), and the rest of that
  server's tasks are skipped.
- Local tasks are killed with their whole process group. SSH tasks get `SIGTERM` and the
  connection is closed.
- There is no "run forever"; give a long task a long timeout.

### Retries

Retries are **off** unless a task sets `retries`, the number of extra attempts:

```toml
[tasks.packages]
cmd_file = "./scripts/packages.sh"
retries = 2          # up to three attempts
retry_delay = "1s"   # default 50ms; "0s" retries straight away
```

- Each attempt gets a fresh timeout and empty output.
- A task that succeeds on a retry isn't a failure.
- Timeouts and cancelled runs are never retried.
- `rerun = "unsafe"` tasks aren't retried, unless they also set `retry_unsafe = true`.

### Checks: run only when needed

A task can carry two extra commands: a `check` that runs first and says whether there is
anything to do, and a `verify` that runs after the command and confirms the change took.

```toml
[tasks.app-config]
description = "Install the app's config"
check  = "grep -q 'version=2.4' /etc/app/app.conf"   # already there? then nothing to do
cmd    = "install -m 644 /tmp/app.conf /etc/app/app.conf"
verify = "grep -q 'version=2.4' /etc/app/app.conf"   # did it take?
sudo   = true
```

| The check exits | gorun |
|---|---|
| `0` | marks the task **unchanged**: its copies, command and verify don't run |
| anything else | runs the task |
| can't finish (timeout, lost connection) | fails the task, rather than run it blind |

- **A task without a `check` (or `check_copies`) always runs.** `gorun doctor` warns about it, and
  about a command with no `verify`; the task still runs.
- **For a task that must run every time**, such as a restart or a report, write `check = "false"`:
  it never passes, and says you mean it. Where the command failing is all there is to confirm,
  write `verify = "true"`. Neither is warned about.
- **Unchanged is a success.** Tasks that depend on it still run, and the run still passes.
- **Verify failing fails the task**, with the verify's exit code. Its reason and the end of its
  output are added to the task's stderr, and tasks that depend on it are skipped.
- **Force:** `--force` on the command line, or **Force** on the web UI's Run page, runs every
  task whatever its check says: checks don't run, so nothing ends unchanged. Verifies still run.
- **Check only:** `gorun check`, or **Check only** on the Run page, is a dry run: only the checks
  run, and nothing is copied, run or verified. Each task ends *unchanged* or *would run*
  (its check found something to do, or it has no check), and history marks the run
  *check only*. A dependent task's check sees the server as it is now, before anything it
  depends on would have changed it. `--force` goes with `gorun run`, not `gorun check`.
- Checks and verifies run the way `cmd` does: same server, `shell`, `sudo`, envvars and
  `timeout`. The timeout covers all three. A retry runs the check again.
- A check runs before the task's copies, so it can't look at the files being copied; use
  `check_copies` for that.
- `check` and `verify` are [templates](#templates), like `cmd`, filled in for each server:

  ```toml
  [tasks.config-dir]
  check  = "test -d {{ .Server.Vars.config }}"
  cmd    = "mkdir -p {{ .Server.Vars.config }}"
  verify = "test -d {{ .Server.Vars.config }}"
  sudo = true
  ```
- The live view shows *checking* and *verifying* as they run, and a task the check skipped
  as `=` *unchanged*. History keeps each one's command, exit code and output.

#### Comparing copies

For a task that copies files, `check_copies = true` compares the MD5 of each file it would copy
(a rendered template, inline content, a file, or every file of a folder) with the file already
on the server. When they all match, the task is unchanged: nothing is copied and its command
doesn't run.

```toml
[tasks.site]
check_copies = true
cmd = "systemctl reload nginx"            # only when a file changed
copy = [{ src = "site", dst = "/srv/www" }]
```

- With a `check` as well, the task is unchanged only when the copies match **and** the check
  exits 0.
- The check's output lists each copy as `same` or `changed`, and for a folder, which files.
- Files on the server that the copy doesn't include are ignored, as the copy ignores them.
- gorun hashes its own files in Go. On the server it uses whichever tool is there: `md5sum`
  (Linux, BusyBox), `md5 -r` (macOS, BSD) or `openssl md5`. Nothing is copied back, so comparing
  a large file costs a few bytes of traffic. A local server's files are hashed in Go too.
- A file that isn't on the server counts as changed, so the task runs.
- **When the server can't compare, the task copies anyway.** If it has none of those tools, or no
  `sh` (a Windows server, say), every copy counts as changed, and the check output says
  `not compared: …, so it is copied`. Copying again is always safe, so a server that can't
  compare never fails a run; it just doesn't get the shortcut.
- Only the contents are compared, not file modes.

### Descriptions and rerun safety

```toml
[tasks.migrate]
cmd = "docker compose run --rm migrate"
description = "Apply database migrations"      # one line: lists, the picker and the live view
details = "Runs every pending migration."        # shown when the task is expanded
rerun = "safe"
```

`rerun` says whether running the task again is harmless:

| Value | Means |
|---|---|
| `safe` | it only converges, like installing a package |
| `unsafe` | it may change the server again or fail, like appending a line. Shown with ⚠, and not [retried](#retries) |
| unset | unknown |

It's a label, not a guard: gorun still runs unsafe tasks when you ask.

### Local-only tasks

> [!WARNING]
> **Upgrading to v0.10.0:** tasks without `local = true` no longer run on local servers. Before,
> a server without SSH settings ran every task it was given; now it runs only tasks marked
> `local = true`. If a local server's list in `gorun list servers` is empty, add
> `local = true` to the tasks it should run.

A task runs on one kind of server only:

| Task | Runs on | Left out on |
|---|---|---|
| `local = true` | [local servers](#ssh-or-local) (no SSH settings) | SSH servers |
| without `local` | SSH servers | local servers |

A task that depends on a left-out task is left out too. This applies to every way of running
tasks, including a bundle checked in the picker, so checking a bundle of remote checks doesn't run
them on your own machine.

### Servers with different distributions

When your servers run different distributions, give a task a part for each family instead of
writing a task and a bundle per distribution:

```toml
[tasks.nginx]
description = "Install nginx"
sudo = true
check = "command -v nginx"            # shared by every distribution
verify = "nginx -v"

[tasks.nginx.debian]                  # Ubuntu, Debian (and Mint, Pop!_OS, Raspbian)
cmd = "apt-get install -y nginx"

[tasks.nginx.redhat]                  # RHEL, Rocky, AlmaLinux, Oracle Linux, CentOS Stream, Fedora
cmd = "dnf install -y nginx"

[tasks.nginx.alpine]
cmd = "apk add nginx"

[tasks.nginx.arch]                    # Arch, Manjaro, EndeavourOS
cmd = "pacman -S --needed --noconfirm nginx"
```

A bundle or server list then names `nginx` once, whatever the servers run.

- When a server has a task with parts, gorun reads its `/etc/os-release` once, after connecting,
  and runs the part for its distribution. A distribution it doesn't know by `ID` is matched by
  `ID_LIKE`, so Zorin or AlmaLinux find their family's part.
- A part may set `cmd`, `cmd_file`, `check`, `verify`, `shell`, `sudo`, `timeout`, `copy`,
  `envvars` and `vars`. They replace the task's own settings; `envvars` and `vars` are merged in,
  the part's winning. Everything else (`description`, `depends_on`, `rerun`, `retries`, ...) is
  the task's.
- A server whose family has no part runs the task's own `cmd`. With no `cmd` there either, the
  server fails before any of its tasks start, and the error says which part to add. Nothing runs
  half-way. `gorun doctor` reports this before a run.
- Templates see the distribution as `{{.OS.ID}}` (`ubuntu`), `{{.OS.Version}}` (`24.04`),
  `{{.OS.Family}}` (`debian`) and `{{.OS.Name}}`. A task that uses them waits for the
  distribution too, which is how to handle a difference between releases:
  `{{if eq .OS.Version "22.04"}}...{{end}}`.
- `distro = "rocky"` on a server or [group](#server-groups-and-tags) (a distribution or a family)
  is used instead of reading `/etc/os-release`, for a server without one or one that says the
  wrong thing.
- The run's output, the dashboard and the history show which distribution each task ran on and
  which part ran.

> [!NOTE]
> A Gorunfile without parts and without `.OS` runs as it always has: gorun reads nothing extra
> from its servers. The [task library](running.md#starting-a-gorunfile-and-the-task-library)
> writes its tasks this way unless you pick one distribution.

## Servers

A server is one `[servers.hosts.<name>]` table. A remote one needs a **login**, and every server
needs **tasks to run**; the rest is optional:

| What | Required? | Where it can be set |
|---|---|---|
| SSH settings | yes, over SSH | an `ssh` table on the server or a [group](#share-one-ssh-login), with at least one key in it |
| a user | no | `username` in that table; else `User` in `~/.ssh/config`, else who gorun runs as |
| a key or password | no | `identityfile` or `password` in that table; else [found as `ssh` finds it](#how-gorun-finds-your-login) |
| tasks | yes, unless `gorun run TASK` names them | `tasks` on the server, on a group it joins, or under `[servers]` |
| `hostname` | no | the server's name is its address when unset |
| `port` | no | `22` when unset |

```toml
[tasks.uptime]
cmd = "uptime"

[servers.hosts.web-1]
hostname = "10.0.0.11"
tasks = ["uptime"]
    [servers.hosts.web-1.ssh]
    username = "deploy"
```

`gorun list servers` shows what each server will run, and `gorun doctor` checks that gorun can log
in. A list under `[servers]` is for every server:

```toml
[servers]
tasks = ["@baseline"]              # what every server runs, unless it says otherwise

[servers.hosts.web-01]
hostname = "web-01.example.com"    # the server's name is used when unset
tags = ["web"]
```

### SSH or local

> [!IMPORTANT]
> A server runs over SSH **only when it has SSH settings**, in its own `ssh` table or from a
> [group](#server-groups-and-tags). A server without them runs on your own machine, and runs
> **only tasks marked [`local = true`](#local-only-tasks)**; every other task runs only over SSH.

```toml
[servers.hosts.db-01]
hostname = "db-01.internal"
    [servers.hosts.db-01.ssh]
    username = "root"
    port = 22
    identityfile = "~/.ssh/id_ed25519"   # or password = "...", but prefer keys
```

- Anything missing (`username`, `port`, `identityfile`, and the real hostname of an alias) is
  read from your SSH config: `config_file` if set, otherwise `~/.ssh/config`.
- `password = "$DEPLOY_PASSWORD"` uses a [saved secret](#passwords-tokens-and-keys), or a variable from
  gorun's environment. The `$NAME` must be the whole value; anything else is used as written.
- Share logins through a [server group](#share-one-ssh-login).
- The global `[ssh]` table only uses `config_file`, and setting it gives **every** server SSH
  settings, so servers that would have run locally then use SSH too, and skip their
  `local = true` tasks.
- gorun opens one SSH connection per server and reuses it for every task.
- Host keys aren't verified, so use gorun on networks you trust.

### How gorun finds your login

If `ssh web-1.example.com` logs you in without asking for a password, gorun can too. Give the server
an `ssh` table with whatever you type for `ssh`, such as the user:

```toml
[tasks.uptime]
cmd = "uptime"

[servers.hosts.web-1]
hostname = "web-1.example.com"     # or a Host name from ~/.ssh/config
tasks = ["uptime"]
    [servers.hosts.web-1.ssh]
    username = "deploy"
```

Nothing to type but the name? Then `config_file = "~/.ssh/config"` in the `ssh` table is enough, also
when you have no such file: it says the server is reached over SSH.

gorun offers these keys, in order:

1. `identityfile`, when the Gorunfile has one. It is then the only key.
2. Every `IdentityFile` your SSH config lists for the host.
3. The keys in `ssh-agent`, unless the SSH config says `IdentitiesOnly yes`.
4. When the SSH config lists none: `id_rsa`, `id_ecdsa` and `id_ed25519` in `~/.ssh`.

With a `password` set, only 1 or 2 are tried before it.

- **A key with a passphrase** works through ssh-agent: run `ssh-add ~/.ssh/id_ed25519`, then start
  gorun from the same terminal. gorun never asks for the passphrase itself.
- **In Docker or a service** there is usually no agent, and `~` is the home of the user gorun runs
  as. Mount a key without a passphrase and name it as `identityfile`.
- The agent is found through `SSH_AUTH_SOCK`, or `IdentityAgent` in the SSH config. On Windows,
  where the built-in agent uses neither, use a key without a passphrase.
- `ProxyJump` and `ProxyCommand` aren't used: gorun connects straight to the server.

When a login is refused, the error lists the user and the keys gorun tried and what it skipped, and
`gorun doctor` says what to do about it.

### Choosing a server's tasks

| On a server | Does |
|---|---|
| nothing | runs `[servers] tasks`, plus its groups' `tasks` |
| `add_tasks = [...]` | runs these as well |
| `skip_tasks = [...]` | leaves these out |
| `tasks = [...]` | replaces the list completely |

`gorun list servers` shows every server's final list. The exact rules are under
[how settings combine](#how-settings-combine).

### Server variables

A server, its group, the bundle it pulls tasks from, or the whole Gorunfile can carry template
data that belongs to the host rather than to a task. Put it in `vars` and read it in any template
as `{{.Server.Vars.KEY}}`:

```toml
vars = { region = "eu-west-1" }          # global: every server

[server_groups.app]
vars = { port = 8080 }                  # group: its members

[bundles.base]
vars = { tier = "web" }                  # bundle: servers that pull it in

[servers.hosts.web-01]
vars = { port = 9090, redirects = ["docs"] }   # host: wins over the group
```

```toml
[tasks.show]
cmd = "echo {{.Hostname}} {{.Server.Vars.region}} {{.Server.Vars.port}}"
```

The layers merge the same way [envvars](#environment-variables-and-secrets) do: global, then each
group in order, then the host, later ones winning, so a host overrides its group. A bundle's vars
only fill in what none of those set. A value can be a string, a number, a boolean, a nested table or a list of tables, and it
can be nested the same way task vars can:

```toml
[servers.hosts.web-01.vars]
port = 9090

[[servers.hosts.web-01.vars.redirects]]
from = "/docs"
to = "https://docs.example.com"
```

```
{{range .Server.Vars.redirects}}
redir {{.from}} {{.to}}
{{end}}
```

Server vars are template data: every template of the server's tasks can read them, the command's
environment gets one only through `envvars`, and they never override a task's own `vars`
(`{{.vars}}`), which is a separate namespace. They are templates themselves: each layer is filled in
for the server, and sees the server's fields and the layers below it (`config =
"{{ .Server.Vars.home }}/conf"` on a group can use a global `home`). `raw = true` on a layer keeps
it as written. Use them for host-specific template data; use
[task vars](#task-variables) for data that belongs to the task and is the same everywhere it
runs, and [envvars](#environment-variables-and-secrets) for anything the command itself needs or
that is a secret.

## Bundles

A bundle is a name for a list of tasks. Use it as `@name` anywhere a task list goes: `[servers]
tasks`, a server's `tasks`, `add_tasks` and `skip_tasks`, a group's `tasks`, another bundle, and
`gorun run name`.

```toml
[bundles.baseline]
description = "Minimal setup every box gets"   # shown by gorun list bundles
tasks = ["timezone", "monitoring-tools"]

[bundles.standard]
tasks = ["greet", "@baseline", "verify"]      # bundles can include bundles
```

A bundle expands to its tasks in order, repeats are dropped, and `depends_on` still applies.

`gorun run baseline` (more names, or a glob, for more bundles) replaces each chosen server's task
list with the bundles' tasks. Named with a task, as in `gorun run baseline verify`, a bundle's tasks
run with the task on every chosen server instead. A task and a bundle can't share a name.

In the picker, check a bundle on the **Tasks** tab with **space**, then go back to **Servers** and
pick the hosts to run it against. While a bundle is checked, each server's tasks pane lists only
that bundle's tasks (and their dependencies).

### Know when a server has changed

Add `watch = true` to a bundle you care about, and [`gorun web`](web.md#bundles) checks regularly that
your servers still have it, every day at 07:00 unless you say when:

```toml
[bundles.baseline]
tasks = ["timezone", "monitoring-tools"]
watch = true                                   # optional, off unless you set it
watch_cron = "0 */6 * * *"                     # optional, every 6 hours; default "0 7 * * *", every day at 07:00
watch_timezone = "Australia/Sydney"            # optional; default the time zone gorun web runs in
```

- **It only looks.** The check is a dry run: it runs the tasks' [checks](#checks-run-only-when-needed)
  and nothing else, so it never changes a server.
- **Which servers:** the ones with the bundle's tasks in their own task list, whether from the server, its
  groups or `[servers]`. A server that isn't meant to have the bundle isn't checked for it.
- **When:** `watch_cron` takes the same five fields as a [schedule's `cron`](schedules.md), `minute hour day
  month weekday`, read in `watch_timezone`. Without one that is the time zone of the machine `gorun web` runs
  on, which in Docker is UTC unless you set `TZ`. It also checks when you turn `watch` on, when `gorun web`
  starts after missing a check, and after a run of the Gorunfile if the last check found something. Bundles
  with different times are checked apart, and each time has its own line on Live.
- **What you see:** a line on [Live](web.md#live), and a message to your
  [webhooks](integrations.md#post-to-slack-discord-teams-or-any-url) only when a server newly needs a change.
- **What it can't tell:** a task without a `check` can't be judged, so gorun says how many steps that is.
  One meant to run every time, with `check = "false"`, is left out: it never counts as a change.

To watch a bundle that comes from a git repository, put it in one of your own:
`[bundles.mine]` with `tasks = ["@web-baseline"]` and `watch = true`.

## Server groups and tags

A **server group** holds settings that servers share by joining it: an `ssh` table, `tasks`, `tags`,
`envvars`, `vars`, `distro` and `log_level`. None is required, and no server has to be in a group.

### Share one SSH login

Make a group, give it an `ssh` table, and name the group in each server's `groups`. This is a whole
Gorunfile:

```toml
[tasks.uptime]
cmd = "uptime"

[server_groups.web]                # 1. a group, called "web"
tasks = ["uptime"]                 #    what its servers run
    [server_groups.web.ssh]        # 2. the login they share
    username = "deploy"
    identityfile = "~/.ssh/id_ed25519"

[servers.hosts.web-1]
hostname = "10.0.0.11"
groups = ["web"]                   # 3. join the group: no ssh table needed

[servers.hosts.web-2]
hostname = "10.0.0.12"
groups = ["web"]
    [servers.hosts.web-2.ssh]
    port = 2222                    # only the port differs; the rest is the group's
```

- To add a shared login to a Gorunfile you have, `[server_groups.web.ssh]` with its `username` and
  `identityfile` is enough. Then put `groups = ["web"]` on each server and take out its own `ssh`
  settings, which would win over the group's.
- `gorun list servers` shows an address with a port for each server that got the login, and `local`
  for one that has none. `gorun doctor -g web` checks that gorun can log in to them.
- **In the web UI:** on **Set up → Servers**, **Add a server group** with its SSH user and identity
  file. Then type the group's name in **groups** when you add or edit a server, leave the server's
  own SSH user and identity file empty, and press **Save**. For a port, **Edit** the group and use
  **Raw**.
- `unknown server group` means the server names a group that isn't in the file, and `unknown bundle`
  or `unknown task` that the group's `tasks` lists one that isn't, often because only part of an
  example was copied.

### Tags, and more than one group

**Tags** label servers so you can pick them (`-t web`, or in the picker). A server's tags are
its own plus its groups'.

```toml
[server_groups.lab]                # every machine in the lab shares one login
tags = ["lab"]
    [server_groups.lab.ssh]
    username = "testuser"
    identityfile = "./ssh-keys/id_ecdsa"

[server_groups.eu]
tags = ["eu"]
tasks = ["server-info"]            # added to what eu servers run
envvars = { REGION = "eu-west-1" }

[servers.hosts.worker-eu-b]
hostname = "10.0.4.12"
groups = ["lab", "eu"]
envvars = { REGION = "eu-central-1" }   # the server wins over its groups
    [servers.hosts.worker-eu-b.ssh]
    port = 2229                         # the rest comes from the lab group
```

## Splitting a large Gorunfile

Move tasks, groups and hosts into their own files with a top-level `include` list. Paths and
globs are relative to the file that names them:

```toml
include = [
  "tasks/*.toml",            # shared tasks and bundles
  "groups/*.toml",           # server groups
  "hosts/*/*.toml",          # one folder per role, one file per fleet
]
```

- Every file is merged into one config, so you can use names from any of them.
- A name defined in two files is an error, and the message names both files. File order never
  changes a value.
- Only the root Gorunfile sets `title`, `log_level`, `max_parallel`, `max_task_parallel`, `ssh`
  and `[servers] tasks`.
- A pattern that matches no files is an error. `*` matches within one folder; `**` is not
  supported.
- A file can be included more than once and is read once. Includes that loop back are an error.
- Included files can include other files.
- Servers are listed in read order: the root file first, then each include in sorted order.
- Relative paths in any file (`cmd_file`, copy sources, `identityfile`) are relative to the root
  Gorunfile.

Check the result with `gorun list servers`, or `gorun list tasks` for the task library.

## Tasks from a git repository

Write a task once, keep it in a git repository, and use it from any Gorunfile. Include it with a
`git::` source, the syntax Terraform and Packer use for modules:

```toml
include = [
  "git::https://github.com/you/task-library.git//web/*.toml?ref=v1.2.0",
  "git::git@bitbucket.org:you/task-library.git//db/*.toml?ref=v1.2.0",   # over SSH
]

[servers]
tasks = ["@web-baseline"]                 # a bundle from the library
```

- **`git::<repository>//<files>?ref=<version>`.** The repository is an `https://` or `ssh://`
  URL, or `git@host:org/repo.git`. After `//` comes a path or glob inside it; without one, gorun
  reads `*.toml` at the top of the repository. `git://` isn't accepted: it is unauthenticated and
  unencrypted.
- **`?ref=` is required**: a tag, a branch or a commit hash. The Gorunfile always says which
  version of the tasks it wants.
- **`Gorunfile.lock`** records the commit each include resolved to. It is written the first time
  an include is used, next to the Gorunfile; commit it. From then on every run uses the locked
  commit, so a moved tag or a new commit on a branch changes nothing until you run
  `gorun update-includes`, which looks every ref up again, rewrites the lock file and
  prints the commits.
- **Credentials** are git's own: your SSH keys, credential helper and `~/.gitconfig` are used, and
  nothing goes in the Gorunfile. gorun never prompts; a repository that needs credentials you
  haven't set up fails with git's message.
- **Cached and offline.** Each commit is fetched once into gorun's cache (`~/.cache/gorun`, or
  `GORUN_CACHE_DIR`). With the lock file and a filled cache, gorun needs no network.
- **Only tasks and bundles.** A file from a git repository can't add servers, groups, schedules or
  global `envvars` and `vars`, so a shared library never changes where, when or with what your
  commands run. It may include other files from the same repository, or other git repositories.
- **Paths are the library's.** A library task's `cmd_file` and copy sources
  are relative to the root of its repository.
- Names follow the usual rule: a name defined both in the library and in your files is an error.
- **Keep a library self-contained.** Its tasks' `depends_on` should name tasks in the library.
  Names are shared across every file, so a library task can depend on a task your Gorunfile
  defines, and gorun reports a missing one when the file loads. But then every Gorunfile that uses
  the library has to define a task with exactly that name, and nothing says so. Put your own steps
  around the library's in your Gorunfile instead:

  ```toml
  [servers]
  tasks = ["prepare", "@lib-deploy"]   # your step, then the library's, in that order
  ```
- **Every run records what it used.** The run's history lists each git include with the ref asked
  for and the commit it ran, under **Task libraries** on its page in `gorun web`, so an old run can
  always be traced to the exact commands.

A task library is an ordinary repository of TOML files, for example:

```
task-library/
  web/base.toml        # [tasks.timezone], [tasks.packages], [bundles.web-baseline]
  web/nginx.toml
  scripts/nginx.sh     # cmd_file = "scripts/nginx.sh" in web/nginx.toml
```

Programs built on the gorun library get the same: `LoadFile` fetches and caches git includes and
writes the lock file. Set `Config.UpdateIncludes` to look refs up again, and read
`Config.Includes` for the commit each one used.

See [recipes/large-inventory](../recipes/large-inventory) for a complete example that splits tasks,
groups and hosts across multiple files.


## Tasks from another stored Gorunfile

`gorun web` started without a Gorunfile keeps Gorunfiles in its history database, each with a
name (see [the web UI](web.md)). One can use another's tasks and bundles with a `stored::` include:

```toml
include = ["stored::base"]

[servers.hosts.web-1]
hostname = "10.0.0.11"
tasks = ["@baseline", "nginx"]            # baseline is a bundle in base
```

As with a git include, only tasks and bundles come along; `base`'s servers, groups and schedules
stay its own. The include is live: a change to `base`'s tasks reaches every Gorunfile that
includes it. It only loads in `gorun web`; anywhere else it is an error, and the web UI's
export adds the shared tasks to the zip so it loads anywhere. A stored Gorunfile can include only other stored
ones: it is kept in the database, not as a file, so it has no folder for a local or git include
to start from.

## Schedules

A `[[schedule]]` table runs a task or bundle on every server, on a cron pattern or once at a
set time. The scheduler runs inside `gorun web`. See [schedules](schedules.md) for the
syntax, time zones and missed runs.

```toml
[[schedule]]
name = "nightly-backup"
target = "@backup"
cron = "0 2 * * *"
timezone = "Australia/Sydney"
```

## How settings combine

Settings are layered: global, then each group **in the order the server lists them**, then the
server itself. A later layer wins.

| Setting | Combines like this |
|---|---|
| `log_level`, each `ssh` field | the last one set wins |
| `envvars` | merged by key, the last one wins (a task's own still win) |
| `tags` | all of them, without repeats |

A server's task list is built like this:

1. If the server sets `tasks`, that list is used, and the global and group lists are ignored.
2. Otherwise it's `[servers] tasks`, then each group's `tasks`, in order.
3. `add_tasks` are added and `skip_tasks` removed. Bundles are expanded first, so
   `skip_tasks = ["@baseline"]` skips the whole bundle. Repeats are dropped.

## Parallelism

| Setting | Controls | Default |
|---|---|---|
| `max_parallel` | servers at once | `0`, all of them |
| `max_task_parallel` | tasks at once on each server | `0`, one at a time; `-1` means all independent tasks together |

Both can be set at the top of the file; `max_task_parallel` can also be set per server.
`--parallel N` overrides `max_parallel` for one run.

## Paths and mistakes

- Relative paths (`cmd_file`, copy sources, `identityfile`, ...) are relative to the Gorunfile,
  so you can run gorun from anywhere. `~/` is your home directory.
- **Mistakes are errors, before anything runs:** unknown keys (a typo like `cmd_flie`: the
  error gives its line and the key you likely meant, and knows `needs` is `depends_on`), unknown
  tasks, groups or bundles, dependency cycles, and skipping a task that another of the server's
  tasks depends on.
- An unknown task in a server's own list is only reported for the servers you're running on, so
  `-s` can still run the others.

## Appendix: keys by section

Every key, grouped by the table it belongs to. A key is optional unless its line says **required**. `gorun init --example` prints the same list in place.

### Top level

| Key | Description |
|---|---|
| `title` | shown in the picker, the TUI and the history |
| `include` | files or globs to merge in, relative to this file; see [splitting a large Gorunfile](#splitting-a-large-gorunfile) |
| `log_level` | `debug`, `info`, `warn` or `error`; servers and tasks inherit it |
| `max_parallel` | servers at once; `0` (default) means all |
| `max_task_parallel` | tasks at once per host; `0` (default) means one at a time, `-1` means all |
| `envvars` | env vars for every task |
| `vars` | template variables for every server (`{{.Server.Vars.KEY}}`); templates themselves |
| `raw` | keep the global `vars` and `envvars` exactly as written |
| `[ssh]` | only `config_file` (or `config`) is used |

### `[tasks.<name>]`

| Key | Description |
|---|---|
| `cmd`, `cmd_file` | **required** (one of them), unless the task has copies or parts per distribution: the command, a [template](#templates) |
| `copy` (also `copies`, `upload`, `files`) | file copies |
| `depends_on` | tasks that must run first |
| `sudo` | run with `sudo -n` |
| `shell` | shell for local hosts (default `sh -c`) |
| `envvars` | env vars for this task (values are templates) |
| `check`, `check_copies` | checks: skip the task when there is nothing to do |
| `verify` | confirm the change after the command |
| `raw` | no templates: use the command, check, verify, envvars, vars and copies as written |
| `vars` | template variables for this task (map, may nest) |
| `log_level` | log level for this task |
| `timeout` | Go duration, default `30m` |
| `retries`, `retry_delay`, `retry_unsafe` | retries |
| `description`, `details`, `rerun` | descriptions and rerun safety |
| `local` | run only on local (no-SSH) servers; without it, the task runs only over SSH |

### `[tasks.<name>.debian]`, `.redhat`, `.alpine`, `.arch`

The task's settings for servers of that family; see [servers with different
distributions](#servers-with-different-distributions). Each may set `cmd`, `cmd_file`,
`check`, `verify`, `shell`, `sudo`, `timeout`, `copy` (`[[tasks.<name>.<family>.copy]]`),
`envvars` and `vars`.

### `[tasks.<name>.copy]` / `[[tasks.<name>.copy]]`

| Key | Description |
|---|---|
| `src` | **required**, or `content`: a file, or a directory copied recursively |
| `src_file` | alias for `src` |
| `render` | fill the `src` file in as a template for each server (files are sent as they are without it) |
| `content` | inline text written to `dst` (a template) |
| `dst` (also `dst_path`, `dest`) | **required**, or `dir`: destination path on the server (a template) |
| `dir` | destination directory, keeping the source file name (a template) |
| `raw` | keep `dst`, `dir` and `content` exactly as written |
| `mode` (also `perm`) | file mode, e.g. `0644` |
| `owner`, `group` | who owns it on the server; needs `sudo = true` on the task |

### `[bundles.<name>]`

| Key | Description |
|---|---|
| `description` | one line, shown in lists |
| `tasks` | **required**: task names and `@bundles` |
| `watch` | `true` has `gorun web` check regularly that servers still have it, and say when one needs a change ([how](#know-when-a-server-has-changed)); off by default |
| `watch_cron` | when `watch` checks, in five fields such as `"0 */6 * * *"`; default `"0 7 * * *"`, every day at 07:00 |
| `watch_timezone` | the IANA time zone of `watch_cron`, such as `"Australia/Sydney"`; default the one `gorun web` runs in |
| `vars` | template variables for the tasks it pulls in |
| `raw` | keep its `vars` exactly as written |

### `[server_groups.<name>]`

| Key | Description |
|---|---|
| `tags` | tags for selection |
| `tasks` | tasks for members |
| `envvars` | env vars for every task |
| `vars` | template variables (merged into the server) |
| `raw` | keep its `vars` and `envvars` exactly as written |
| `log_level` | log level |
| `distro` | its servers' distribution or family, used instead of reading `/etc/os-release` |
| `[ssh]` | the login its servers share: `username`, `port`, `identityfile`, `password`, `config_file` |

### `[[schedule]]`

`name` (required, unique), `description`, `target` (a task or `@bundle`, required), `cron`
(five fields) or `at` (one time), `timezone` (IANA name, default UTC) and `missed` (`skip`,
the default, or `run`). See [schedules](schedules.md).

### `[servers]`

| Key | Description |
|---|---|
| `tasks` | tasks every host runs |

### `[servers.hosts.<name>]`

| Key | Description |
|---|---|
| `hostname` | address to connect to (the name is used when unset) |
| `groups` | server groups to join, in order |
| `tags` | tags for selection |
| `tasks` | replaces the global and group task lists |
| `add_tasks`, `skip_tasks` | append to / remove from the task list |
| `envvars` | env vars for every task on this host |
| `vars` | template variables for this host (read as `{{.Server.Vars.KEY}}`) |
| `raw` | keep its own `vars` and `envvars` exactly as written |
| `log_level` | log level for this host |
| `max_task_parallel` | tasks at once on this host, instead of the file's |
| `distro` | its distribution (`ubuntu`, `rocky`, ...) or family, used instead of reading `/etc/os-release`; only tasks with [parts per distribution](#servers-with-different-distributions) need it |
| `[ssh]` | **required** for a remote server, unless a group it joins has one: `username`, `port`, `identityfile`, `password`, `config_file` |
