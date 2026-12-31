# Running gorun

**Contents**

- [The basics](#the-basics)
- [The picker](#the-picker)
- [Watching a run](#watching-a-run)
- [Running without the picker (scripts and CI)](#running-without-the-picker-scripts-and-ci)
- [Choosing servers and tasks](#choosing-servers-and-tasks)
- [Starting a Gorunfile and the task library](#starting-a-gorunfile-and-the-task-library)
- [Checking a Gorunfile before you run it](#checking-a-gorunfile-before-you-run-it)
- [Linting and the doctor](#linting-and-the-doctor)
- [Why a run failed](#why-a-run-failed)
- [History](#history)

## The basics

```bash
gorun                   # pick servers and tasks, then run
gorun -v                # the same, listing every task while it runs
gorun run               # run everything, no picker
gorun run deploy        # run one task (and what it depends on), or a bundle
gorun run --plain       # plain text instead of the live view, e.g. for CI
gorun run --parallel 4  # at most 4 servers at a time
gorun run --force       # run tasks even when their check says nothing changed
gorun check             # dry run: only run the checks, and say which tasks would run
```

gorun uses `./Gorunfile`, or the nearest `Gorunfile` in a parent folder, so these work from
anywhere in a project; `-f PATH` names another (`gorun run -f prod/Gorunfile`). `gorun help`
lists the commands, and `gorun help run` the options of one.

## The picker

A bare `gorun` starts in the picker. **Nothing runs until you select it.**

![the server picker with groups and tags selected and one server's tasks expanded](screenshot-picker.png)

1. **Pick servers** with **space** (or a click). Picking a **group** or **tag** picks all of its
   servers, and **a** picks everything shown.
2. **Search** with **/**, then type. The match is fuzzy: `wp` finds `web-prod-1`. **enter** keeps
   the search and goes back to moving around; **esc** clears it.
3. **Check the tasks.** The right-hand pane lists the tasks of the server under the cursor. Press
   **tab** to move into it, then untick a task to leave it out of this run; tasks that need it are
   unticked too. **v** lists every server's tasks at once instead.
4. **Press enter**, or click **Run**. gorun shows what is about to run and where, and asks:
   **enter** again runs it, **d** does a dry run, which says what would change and changes nothing,
   and **esc** goes back with your choices kept.

![Ready to run? with the servers and tasks about to run](screenshot-review.png)

The line above the panes says what to do next, then how much is picked. The bottom line shows the
keys you need most, and **?** the rest.

![the picker searched for the web servers](screenshot-picker-filter.png)

A checkbox shows `[✓]` when all of a group's servers are picked, `[-]` when some are, and `[ ]`
when none are. A server's row shows how many of its tasks are ticked when some are left out, e.g.
`11/15 tasks`.

Press **→** on a server to see its details: hostname, SSH user, port, identity file, groups, tags
and vars. A password shows as `********`. Env vars are listed in a table that opens and closes with
space or enter.

The **Tasks** tab lists the bundles (each marked `@`), then every task once, by name. Open a task
with **→** to see the tasks that need it; `gorun list tasks` shows the whole dependency tree. Beside
the list is the selected one: for a bundle, the tasks it runs; for a task, its description, its
command (a command file's contents too), and its **Copies**, **Check**, **Verify**, execution
settings, env vars and vars, which open one by one. Command previews substitute configured
`${NAME}` values; unresolved placeholders stay as written. The headings name what each part does (a
single copy shows its source and destination), so it shows even folded, and a task without one says
`none`. In the live view, an expanded task lists its copies before its command, and marks them
*copying…* while they upload. Press **tab** to move to the details, **↑/↓** to choose a part and
**enter** to open or close it, then **tab** to go back. Press **ctrl+e** on a file-backed task to
open its `cmd_file` in `$EDITOR` (`vi` if unset); gorun exits when the editor closes.

![the Tasks tab with a task's details beside the list](screenshot-tasks.png)

Press **/** on the Tasks tab to search it. Type to narrow it: a task or bundle
shows when its name, description, command, copies, check or verify matches, along with the
entries it sits under. **enter** keeps the search and returns to moving around, and **esc**
clears it (a second **esc** goes back to the servers). While you type, letters are text, so
**q** and the other keys don't act on the tree.

Press **space** on a bundle to check it, then go back to **Servers** and
pick the hosts to run it against. The tasks pane lists only the checked bundles' tasks (and
their dependencies), and that is what runs instead of each server's own pipeline. Each server
still runs only the tasks of its kind: [`local = true`](gorunfile.md#local-only-tasks) tasks on
local servers, the rest over SSH. Press **space** on the bundle again to uncheck it. **History**
shows [past runs](#history). Press the number shown before a tab's name to go to it, or
**shift+tab** for the next one.

Command-line filters narrow what the picker offers: `gorun run baseline -t prod`
opens a picker with just those servers and tasks.

Every screen moves the same way, with [the arrow keys or vim keys](#moving-around), and the mouse works
too: click a row, a checkbox, a tab or a button, and scroll with the wheel.

| Key | Does |
|---|---|
| space, click | pick what is under the cursor: a server, group, tag or task; on Tasks, check a bundle |
| a | pick everything shown, again for nothing: every server; in the tasks pane, all of this server's tasks; on Tasks, every bundle |
| n | pick nothing |
| enter, r | run what is picked: it asks first, and offers a dry run |
| A | pick every server and run |
| tab | switch between the servers and tasks panes |
| → / ← | show / hide a server's details, env vars or vars; open / close groups and tags |
| e / c, E / C | show / hide the details of this server, or of every server |
| v | tasks pane: every server's tasks / the server under the cursor |
| / | search; while you type, backspace deletes a letter, ctrl+w a word and ctrl+u the lot |
| 1, 2, 3 | go to Servers / Tasks (with the bundles) / History |
| ? | show every key |
| esc, q | clear the search, then quit |
| ctrl+c | quit without running anything |

The older alt+letter keys (alt+s, alt+d, alt+a, alt+v, alt+e, alt+c), and ctrl+s / t / h for the
tabs, still work.

### Moving around

Every screen (the picker and its tabs, the live view, the history and the `gorun list` trees) takes
the plain keys and the vim keys that do the same, so use whichever you know:

| Key | Vim | Does |
|---|---|---|
| ↑ / ↓ | k / j | move up / down |
| ← / → | h / l | close or go back / open |
| home / end | gg / G | go to the top / bottom |
| pgup / pgdn | ctrl+u / ctrl+d | move a page up / down (the vim keys move half a page) |
| tab | H / L, ctrl+w h / l / w | switch between the left and right pane |
| 1, 2, 3 or shift+tab | gt / gT | go to a tab, or the next one |
| / | / | search what the screen lists: type, **enter** keeps it, **esc** clears it |
| ? or ctrl+k | ? | show or hide the help |

What a search matches is picked out in the list, including on the row under the cursor.
While a search is being typed, every key is text, so **q**, **j** and the rest go into it.

## Watching a run

The live view shows how far the whole run has got, then a line per server: its progress, and the task
it is on.

![gorun provisioning ten servers in parallel](screenshot.png)

- **↑ / ↓** move between servers, and **enter** shows or hides a server's tasks.
- **v** switches to the verbose view, which lists every task. There, **enter** opens a task's output,
  and the view stays open when the run ends, so you can read it.
- **/** searches the servers by name or address, and **?** lists every key.
- **q** stops the run. It asks first: **q** again stops it, and any other key keeps it going.
  **ctrl+c** stops it at once. gorun then waits for the running tasks to stop.

![verbose view listing every server's tasks](screenshot-verbose.png)

![a task's output opened inline](screenshot-output.png)

**While a task uploads a file or directory,** its line shows a bar, the percentage, the size sent
and the rate (see [upload progress](gorunfile.md#upload-progress)):

![gorun uploading a 1 GB release to three servers](screenshot-upload.png)

A spinner on a server means no task is running there right now: it's `connecting to host`, or
`waiting for next task`.

**When a task fails,** a red box shows the reason, the exit code, the end of stderr, the likely fix
when gorun knows the error, and the tasks skipped because of it. The other servers carry on, and gorun exits with status 1.

![a failed task, with the tasks it caused to be skipped](screenshot-failure.png)

In the verbose view the failed task is marked ✗ and opens by itself:

![verbose view with the failed task open](screenshot-failure-verbose.png)

## Running without the picker (scripts and CI)

`gorun run` skips the picker and runs what you name, or with no names everything the filters
select. Scripts, CI jobs and cron
need it: with no terminal there is no picker, so gorun stops with an error rather than run
anything you didn't ask for.

To run tasks on a timetable, add [schedules](schedules.md) to the Gorunfile and keep `gorun web`
running: it fires them, with pause, skip and a history of every run. Running `gorun run` from cron
works too, if you'd rather not keep a service up.

When the output isn't a terminal, or with `--plain`, gorun prints plain lines: the plan, then one
line per finished task, with the end of stderr for failures. A large upload prints a line about
every 10%. Add `-v` to print every task's output. The last line sums up the run, even when it
failed, so a log is easy to read and to `grep`:

```text
summary: 3 servers, 12 tasks, 9 ok, 1 unchanged, 1 skipped, 1 failed (4.213s)
```

A `gorun check` run ends with its `N would run, N unchanged` line instead. Ctrl+C
prints `abort: received interrupt, waiting for running tasks to stop (press ctrl+c again to force
quit)` straight away. gorun then waits for running tasks to stop, skips the rest and prints the
summary line last. A second Ctrl+C quits at once with exit code 130, without waiting or printing
the summary.

```bash
gorun run --plain -t prod
```

## Choosing servers and tasks

```bash
gorun run -s web-prod-1 -s db-primary   # these servers
gorun run -s 'web-*' -x 'web-canary-*'  # these, but not the canaries
gorun run -t prod                       # servers tagged prod
gorun run -t prod -t web -g eu          # servers matching all of these
gorun run verify                        # one task (and what it depends on)
gorun run 'deploy-*'                    # every matching task
gorun run baseline                      # a bundle: replaces each server's task list
gorun run 'web-*' -t prod               # combine matching bundles on prod servers
gorun -t prod                           # the picker, with only the prod servers
```

- `-s` (`--server`), `-x` (`--exclude`), `-t` (`--tag`) and `-g` (`--group`) choose servers.
  More `-s` add servers; `-x` removes them. More `-t` and `-g` must **all** match.
- Tasks and bundles are named alike. Naming only bundles replaces each chosen server's task list
  with the bundles' tasks; naming a task, alone or with bundles, runs those on every chosen server.
- Names, `-s` and `-x` take globs (`*`, `?`, `[a-z]`). Quote them so the shell leaves them alone.
- A name that doesn't exist is never guessed: gorun stops with exit code 2 and names the closest
  ones (`no task or bundle "deploi"; did you mean deploy?`). A task and a bundle can't share a
  name; `gorun doctor` reports it.

> [!CAUTION]
> `gorun run X` runs X on **every** selected server, even ones that don't normally run it, and
> ignores `skip_tasks`. Aim it with `-s`, `-t` or `-g`. Only the server kind still
> applies: a [`local = true`](gorunfile.md#local-only-tasks) task runs only on local servers, and
> any other task only over SSH.

## Starting a Gorunfile and the task library

```bash
gorun init  # asks for your servers, the login and some starting tasks
gorun init prod/Gorunfile --hosts 'web1=10.0.0.5,web2=10.0.0.6:2222' --user deploy \
    --add service:pkg=nginx,svc=nginx,name=nginx --add fail2ban
gorun add package:nginx           # write a task that installs nginx
gorun add                         # what else it can write: the task library
gorun add --distro alpine         # only the entries with Alpine tasks
gorun add firewall-port:port=443  # give a value by its name
gorun add chrony --distro rocky   # only Rocky's commands, for a Gorunfile of Rocky servers
```

`gorun init` writes a Gorunfile with a server group, your servers, a `@setup` bundle of the tasks you
pick, and those tasks; it never overwrites a file and checks that what it wrote loads. In a
terminal, once it has the servers and the login, it logs in to each one, as `gorun doctor` does, and
shows what it runs, or what failed and how to fix it; check again once fixed, change the servers,
or go on. After writing the file it offers a dry run (`gorun check`), which shows what the tasks would
change and changes nothing. Without a terminal, give the servers with `--hosts`; nothing is
checked. It doesn't ask which distribution the servers run: when they all run one family, it
writes only that family's commands; otherwise each task is written with a [part for each distribution](gorunfile.md#servers-with-different-distributions)
the entry has, and gorun reads each server's `/etc/os-release` and runs its part, so the servers
can be any mix. With `--distro`, it writes only that distribution's commands and tags the group
with its family, such as `redhat`, so a later `gorun add` does the same.

### Starting a task

`gorun add` writes the first draft of a task for you. The five **starters** are the everyday ones:

| You type | The task it writes |
|---|---|
| `gorun add package:nginx` | installs a package |
| `gorun add service:nginx` | installs a package, starts its service, and starts it at boot. If the service has another name: `service:pkg=redis,svc=redis-server` |
| `gorun add user:deploy` | adds a user with a home folder |
| `gorun add folder:/srv/app` | makes a folder. Also takes `owner` (`root`) and `mode` (`755`) |
| `gorun add file:src=app.conf,dst=/etc/app/app.conf` | copies a file from beside your Gorunfile, and again whenever you change it. Also takes `mode` (`644`) |

It is an ordinary task in your own Gorunfile, with its check, command and verify there to read:

```toml
[tasks.nginx]
description = "Install nginx"
check = "dpkg -s nginx 2>/dev/null | grep -q 'ok installed'"
cmd = "apt-get update && apt-get install -y nginx"
verify = "dpkg -s nginx 2>/dev/null | grep -q 'ok installed'"
envvars = { DEBIAN_FRONTEND = "noninteractive" }
sudo = true
retries = 2
rerun = "safe"
```

- **It is yours.** Change it as you like. gorun never changes it afterwards, so updating gorun can't
  break it, and a better starter in a newer gorun doesn't reach tasks you already have.
- **It is written for your servers.** When gorun knows they all run one distribution, from their
  `distro`, their tags, or in the web UI from earlier runs, it writes that one's commands. Otherwise
  the task has a [part for each distribution](gorunfile.md#servers-with-different-distributions).
- **When something changes on a distribution**, the task's verify fails and says so, and you fix that
  line, as in any task you wrote. The starters are tested every week on Ubuntu, Debian, Rocky,
  Fedora, Alpine and Arch.
- **Run it** with `gorun check nginx`, which only looks, then `gorun run nginx`. To do it on every run,
  list it in a server's tasks or in a bundle.

In a terminal, `gorun add package` asks which package. The file starter sends the file to `.gorun/` in
the login user's home folder and moves it into place as root, since that user can't write to `/etc`.
Like every copy, it needs `scp` on the server; if a small RHEL or Fedora image says `scp: command not
found`, install `openssh-clients` there.

### The task library

The starters are part of the **task library**, a catalog built into gorun, which has bigger tasks too. Each entry is written for each distribution's
package manager and init system, under the same task names, and every one has a check that skips
it when there is nothing to do and a verify that confirms the change:

| Entry | What it does | Ubuntu, Debian | RHEL, Rocky, Alma, Fedora | Alpine | Arch |
|---|---|---|---|---|---|
| `package` | install one package | apt-get | dnf | apk | pacman |
| `service` | install a package, start its service at boot | apt-get, systemd | dnf, systemd | apk, OpenRC | pacman, systemd |
| `user` | add a user | useradd | useradd | adduser | useradd |
| `file` | copy a file into place | ✓ | ✓ | ✓ | ✓ |
| `folder` | make a folder | ✓ | ✓ | ✓ | ✓ |
| `docker` | install Docker Engine | Docker's install script | Docker's dnf repository | apk, OpenRC | pacman |
| `fail2ban` | ban addresses after failed SSH logins | ✓ | ✓ (from EPEL) | ✓ | ✓ |
| `firewall-port` | allow one TCP port | ufw | firewalld | | |
| `auto-updates` | apply updates automatically | unattended-upgrades | dnf-automatic | | |
| `chrony` | keep the clock in sync | ✓ | ✓ | ✓ | ✓ |
| `timezone` | set the time zone | timedatectl | timedatectl | /etc/localtime | timedatectl |
| `disk-alert` | fail when a filesystem is nearly full | ✓ | ✓ | ✓ | ✓ |
| `facts` | report the distribution, kernel, CPUs, memory, disk, uptime and addresses | ✓ | ✓ | ✓ | ✓ |

The web UI's assistant builds on the library too: when a request for tasks is one an entry does,
such as "open port 8080 in the firewall", it is shown that entry, written for the servers'
distribution with the request's port, package or time zone, and starts from it.

**Supported releases.** The tasks are written and tested for these releases, and `gorun doctor` warns
about any server running an older one or a distribution the library has no tasks for:

- Ubuntu 22.04 and newer, Debian 12 and newer (apt)
- RHEL, Rocky Linux, AlmaLinux and Oracle Linux 8 and newer, CentOS Stream 9 and newer, Fedora 40
  and newer (dnf)
- Alpine 3.18 and newer (apk, OpenRC)
- Arch and its derivatives (pacman): rolling, so there is no release to check

`gorun add` and `gorun init` still write tasks for any release of the chosen family, so a warning from
`gorun doctor` is the signal to check a server, not a refusal. The minimums are the `releaseMinimum`
table in `support.go`. An old release may still work, but a task can fail at its first step, such
as `apt-get update` on an end-of-life Ubuntu, which the library doesn't work around.

`--distro` takes `ubuntu`, `debian`, `rhel`, `rocky`, `alma`, `fedora`, `alpine` or `arch` (or the
family: `debian`, `redhat`, `alpine`, `arch`), or `any`. Without it, `gorun add` uses the one all
your servers run, when their tags or `distro` say, else it writes every distribution's part. With one distribution, an entry with no tasks for it is refused. Written for
every distribution, an entry that has no tasks for some (`firewall-port` and `auto-updates` have
none for Alpine and Arch) fails on those servers before anything runs, and `gorun doctor` says so
first. Package and service names can differ between distributions (`redis-server` on Debian,
`redis` elsewhere), so set `pkg` and `svc` for yours.

Values may hold letters, digits and `. _ : / @ + = -` only, because they are written into
commands. The bigger entries are written from each distribution's documented commands; try a new one
with `gorun check` (a dry run) before the first real run.

The web UI has the same: **Tasks → Add a task** has the starters, **Library** adds an entry to the open Gorunfile, and **Gorunfiles →
Set one up with a few questions** is `gorun init` (see [the web UI](web.md#library)).

## Checking a Gorunfile before you run it

```bash
gorun list            # all of it: servers, tasks, bundles, groups and tags
gorun list servers    # each server, its groups and tags, and the tasks it will run
gorun list tasks      # every task, as a dependency tree
gorun list bundles    # every bundle, and what it expands to
gorun list groups     # every group, and its servers
gorun list tags       # every tag, and its servers
gorun dump-tasks DIR  # each task as a runnable shell file in DIR
```

In a terminal each list opens as a tree you can fold: **enter** or **→** opens an entry, **←**
closes it, **e** / **E** open everything under the cursor / everything, **c** / **C** close them,
and **q** quits. With `--plain`, or when piped, the whole tree is printed, ready for `grep`.

The filters apply, so this shows exactly what a `-t prod` run would do:

```bash
gorun list servers -t prod --plain
```

```
web-prod-1 (localhost:2223)
    groups: lab, prod
    tags: lab, prod, web
    ├── greet
    ├── packages (retries: 1)
    ├── timezone
    ...
```

## Linting and the doctor

```bash
gorun doctor           # the Gorunfile, then is each server ready? (changes nothing)
gorun doctor -t prod   # only some servers: the usual filters apply
gorun doctor --no-ssh  # only the Gorunfile, suggestions too; exit 1 on an error
```

`gorun doctor` first checks the Gorunfile for mistakes and risks that loading it doesn't catch,
most serious first (`--no-ssh` stops there, and lists the suggestions too):

- **error**: `apt-get install`, `dnf install` or `yum` without `-y`, or `pacman -S` without
  `--noconfirm` (each waits for an answer and hangs), a secret written
  into the Gorunfile (an `envvars` key such as `API_TOKEN` or `DB_PASSWORD` with a value that isn't
  a `$VAR`), an SSH password in the file, a private key readable by others, and a `cmd_file`,
  copy source or `identityfile` that can't be read.
- **warning**: a `$NAME` in `envvars` or an SSH `password` that is neither a [saved
  secret](gorunfile.md#passwords-tokens-and-keys) nor in gorun's environment, a server tagged with one distribution family (`redhat`, `debian`, ...) or with a
  `distro` that runs a task using another family's tools, such as `apt-get` on a `redhat` server,
  which would fail there, or a task with parts per distribution that has none for it; a task's
  `redhat` part (or another) using another family's tools; a command that needs root (`apt-get`, `systemctl`, `ufw` and the like) without
  `sudo = true`, a download piped into a shell, `retries` on a `rerun = "unsafe"` task without
  `retry_unsafe`, two servers that are the same host and user, and an empty bundle. Last come the
  tasks with no `check` (they run every time, and gorun can't tell if the work is done) and those with
  no `verify` (nothing confirms the change took), one warning for each that names every such task. A
  task that only copies files needs `check_copies` or a `check`, and no verify. To say that a task has none on purpose, see
  [checks](gorunfile.md#checks-run-only-when-needed).
- **suggestion**: a task nothing uses, or one with no `rerun` setting.

Then it connects to each chosen server and checks: that it can log in (and, if not, what to
try), who it logs in as, its distribution and whether the task library has tasks for it, that a
server's `distro` names the family it really runs (a warning, since a run would use the wrong part), whether
every task with parts per distribution has one for it (a failure, since the run would stop there), whether `sudo -n` works (a failure when a task uses
`sudo = true`), free space on `/`, the clock against this machine's, and systemd (or OpenRC on Alpine). It also reads the release:
a distribution the library has no tasks for, or a release older than the library supports (see
`releaseMinimum` in `support.go`: Ubuntu 22.04, Debian 12, RHEL and its rebuilds 8, Fedora 40,
Alpine 3.18, Arch is rolling), is a warning that says what is supported. Old releases are a
warning rather than a failure, because some tasks may still work. Each problem
comes with what to run to fix it. It exits 1 when a server fails, so it can gate a pipeline.

In a terminal it opens as a tree you can fold, like the `gorun list` lists; with `--plain`, or
piped, they print in full. The web UI has the same as the **Lint** and **Doctor** pages.

## Why a run failed

```bash
gorun why                     # the newest failed run of this Gorunfile
gorun why -f other/Gorunfile  # of another one; in a folder with no Gorunfile, of any
```

After a failed run, gorun says `see why with: gorun why`. It reads the run from the
history and prints each failed task with the servers it failed on (servers that failed the same
way are listed together), the command, the last lines it printed, a likely fix when the error is
a common one (a missing program, a missing `sudo`, the package manager's lock, a full disk, DNS,
an SSH login), the tasks it held up, and the command that runs it again on just those servers:

```
"Shop", Mon 7 Dec 09:12 on laptop: 1 of 8 tasks failed, 1 skipped

web-1, web-2: nginx-install failed with exit code 100
  command: apt-get install -y nginx
  it printed:
    E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 812 (unattended-upgr)
  likely fix: Another package manager is running, often the automatic updates on a new server. Run again in a minute, or give the task retries = 3 and retry_delay = "30s".
  skipped there because of it: nginx-service
  run it again: gorun run nginx-install -s web-1 -s web-2
```

A task whose command worked but whose [verify](gorunfile.md#checks-run-only-when-needed) failed is
reported as such. With nothing it recognises, it shows what the task printed and no guess. The
web UI's History page shows the run in more detail with the same likely fixes, and can
[run it again on the failed servers](web.md#history).

## History

Every run is saved: the servers, every task's command, output, exit code and duration, and
whether the run succeeded.

Open it from the picker's **History** tab (**3**), or with `gorun history`:

![the History tab listing recent runs](screenshot-history.png)

The newest run is first. Press **enter** to open one. A failed run opens on the first task that
failed, with its output and, when gorun knows the error, the likely fix. Otherwise open a server to see its tasks,
slowest first; the pane on the right shows how the selected one went and what it printed, with its
command and vars one key away:

![a failed run opened on the task that failed](screenshot-history-run.png)

| Key | Does |
|---|---|
| ↑ / ↓ | move |
| enter | open a run, a server's tasks, or a detail |
| tab | move between the servers and tasks and the details |
| / | search the runs, or an opened run's servers and tasks |
| y | copy the task's command to the clipboard |
| d | delete the run (asks first: **y** deletes it) |
| t | keep only the newest runs (asks how many) |
| esc, q | clear the search, then go back |
| ? | show every key |

**Where it's stored:** a SQLite file: `GORUN_DB_PATH` when it is set (created if it doesn't exist
yet), otherwise `~/.gorun/gorun.db`. A `gorun.db` in the folder you run from is not used.

**Postgres or MySQL instead:** set `GORUN_DB_PATH` to a `postgres://` or `mysql://` URL, and a team
shares one history. See [where gorun keeps its history](storage.md) for setting one up.

The [web UI](web.md#history) shows the same history at `http://localhost:8080/history`, from the
same database. Programs built on the gorun library can save their runs
to the same database with the [history package](history.md), so they show up here too.
