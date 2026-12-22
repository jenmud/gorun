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

1. **Select servers** with **space** (or a click). Selecting a **group** or **tag** selects all of
   its servers.
2. **Press / to filter**, then type. The match is fuzzy: `wp` finds `web-prod-1`. **enter**
   keeps the filter and goes back to moving around; **esc** clears it.
3. **Check the tasks.** The right-hand pane lists the tasks of the server under the cursor. Press
   **tab** to move into it, then untick a task to leave it out of this run; tasks that need it are
   unticked too. **alt+v** lists every server's tasks at once instead.
4. **Press enter** to run.

![the picker filtered to the web servers](screenshot-picker-filter.png)

A checkbox shows `[x]` when all of a group's servers are selected, `[-]` when some are, and `[ ]`
when none are. A server's row shows how many of its tasks are ticked, e.g. `11/15 tasks`.

Press **→** (or **l**) on a server to see its details: hostname, SSH user, port, identity file, groups, tags
and vars. A password shows as `********`. Env vars are listed in a table that opens with space or
enter.
The **Tasks** tab keeps the dependency tree on the left and previews the selected task on the
right: its description, details, command (including command-file contents), execution settings,
config/task env vars, and config/task vars. Command previews substitute configured `${NAME}` values;
unresolved placeholders stay as written. Under the command are the task's **Copies**, **Check** and
**Verify**: each heading names what it does (a single copy shows its source and destination),
so it shows even folded, and a task without one says `none`. In the live view, an expanded task
lists its copies before its command, and marks them *copying…* while they upload. Description and details stay open; the other sections start collapsed. Execution settings and env vars appear as tables when expanded. Press **tab** to
focus the details pane (or **L**), **↑/↓** to select a section, and **enter** or **→** to expand/collapse it.
Use **pgup/pgdn**, **ctrl+u/ctrl+d** or **home/end** to scroll the details, then press **tab** (or **H**) to return to the tree.
Press **ctrl+e** on a file-backed task to open its `cmd_file` in `$EDITOR`
(`vi` if unset); gorun exits when the editor closes.

![the Tasks tab with task details and execution settings beside the dependency tree](screenshot-tasks.png)

Press **/** on the Tasks tab to filter the tree. Type to narrow it: a task or bundle
shows when its name, description, command, copies, check or verify matches, along with the
entries it sits under. **enter** keeps the filter and returns to moving around, and **esc**
clears it (a second **esc** goes back to the servers). While you type, letters are text, so
**q** and the other keys don't act on the tree.

The **Tasks** tab lists the bundles first (each marked `@`, with the tasks it runs under it),
then every task. Press **space** on a bundle to check it, then go back to **Servers** and
select the hosts to run it against. The tasks pane lists only the checked bundles' tasks (and
their dependencies), and that is what runs instead of each server's own pipeline. Each server
still runs only the tasks of its kind: [`local = true`](gorunfile.md#local-only-tasks) tasks on
local servers, the rest over SSH. Press **space** on the bundle again to uncheck it. **History**
shows [past runs](#history). Press **shift+tab** (or **gt**) to move between tabs, or the number shown before a tab's name to
jump to it, and **?** or **ctrl+k** for a list of every shortcut.

Command-line filters narrow what the picker offers: `gorun run baseline -t prod`
opens a picker with just those servers and tasks.

Every screen moves the same way, with [vim keys or the arrow keys](#moving-around).

| Key | Does |
|---|---|
| / | filter; while you type, backspace deletes a letter, ctrl+w a word and ctrl+u the lot |
| j / k, ↑ / ↓, mouse wheel | move |
| space, click | select the row under the cursor (in the tasks pane, tick or untick a task; on Tasks, check a bundle) |
| tab, L / H, ctrl+w l / h | switch between the servers and tasks panes |
| l / h, → / ← | show / hide a server's details; open / close its env vars |
| alt+v | tasks pane: the server under the cursor / every server |
| alt+e / alt+E | show the details of this server / every server |
| alt+c / alt+C | hide the details of this server / every server |
| alt+s | select all: every server shown (again to deselect them); in the tasks pane, all of this server's tasks; on Tasks, every bundle shown |
| alt+d | deselect all: every server; in the tasks pane, all of this server's tasks; on Tasks, every bundle |
| enter | run the selection |
| alt+a | select every server and run |
| shift+tab, gt / gT | next / previous tab |
| 1 – 3, ctrl+s / t / h | jump to Servers / Tasks (with the bundles) / History |
| ?, ctrl+k | show all shortcuts |
| esc, q | clear the filter, then quit |
| ctrl+c | quit without running anything |

### Moving around

Every screen (the picker and its tabs, the live view, the history and the `gorun list` trees) takes
vim keys and the plain keys that do the same, so use whichever you know:

| Vim | Plain | Does |
|---|---|---|
| j / k | ↓ / ↑ | move down / up |
| h / l | ← / → | collapse or go back / expand or open |
| gg / G | home / end | go to the top / bottom |
| ctrl+u / ctrl+d | pgup / pgdn | half a page up / down (pgup and pgdn move a whole page) |
| ctrl+w h / l, H / L | tab | move to the left / right pane |
| ctrl+w w | tab | move to the next pane |
| gt / gT | shift+tab | next / previous tab |
| 1 – 3 | ctrl+s / t / h | go to the 1st to 3rd tab |
| / | / | filter what the screen lists: type, **enter** keeps it, **esc** clears it |
| ? | ctrl+k | show or hide the help |

The filter's matches are picked out in the list, including on the row under the cursor.
While a filter is being typed, every key is text, so **q**, **j** and the rest go into the filter.

## Watching a run

The live view shows a progress bar per server and what each one is doing:

![gorun provisioning ten servers in parallel](screenshot.png)

- **j / k** (or **↑ / ↓**) move between servers, **enter** or **l** shows a server's tasks, **h** hides them.
- **/** filters the servers by name or address, and **?** lists every key.
- **v** switches to the verbose view, which lists every task. There, **enter** opens a task's output.
- The view stays open when the run ends, so you can read the output. **q** quits.

![verbose view listing every server's tasks](screenshot-verbose.png)

![a task's output opened inline](screenshot-output.png)

**While a task uploads a file or directory,** its line shows a bar, the percentage, the size sent
and the rate (see [upload progress](gorunfile.md#upload-progress)):

![gorun uploading a 1 GB release to three servers](screenshot-upload.png)

A spinner on a server means no task is running there right now: it's `connecting to host`, or
`waiting for next task`.

**When a task fails,** a red box shows the reason, the exit code and the end of stderr. The rest of
that server's tasks are skipped, the other servers carry on, and gorun exits with status 1.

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
gorun add                         # the library: what each entry does, asks for and runs on
gorun add --distro alpine         # only the entries with Alpine tasks
gorun add firewall-port:port=443  # save one entry's tasks into the Gorunfile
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

The **task library** is a catalog built into gorun. Each entry is written for each distribution's
package manager and init system, under the same task names, and every one has a check that skips
it when there is nothing to do and a verify that confirms the change:

| Entry | What it does | Ubuntu, Debian | RHEL, Rocky, Alma, Fedora | Alpine | Arch |
|---|---|---|---|---|---|
| `package` | install one package | apt-get | dnf | apk | pacman |
| `service` | install a package, start its service at boot | apt-get, systemd | dnf, systemd | apk, OpenRC | pacman, systemd |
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
family: `debian`, `redhat`, `alpine`, `arch`), or `any`. Without it, `gorun add` uses the family the
Gorunfile's server tags name, as a Gorunfile from an older `gorun init` has, else it writes every
distribution's part. With one distribution, an entry with no tasks for it is refused. Written for
every distribution, an entry that has no tasks for some (`firewall-port` and `auto-updates` have
none for Alpine and Arch) fails on those servers before anything runs, and `gorun doctor` says so
first. Package and service names can differ between distributions (`redis-server` on Debian,
`redis` elsewhere), so set `pkg` and `svc` for yours.

`gorun add` saves the entry's tasks into the Gorunfile; they run once a server or bundle lists them.
Values may hold letters, digits and `. _ : / @ + = -` only, because they are written into
commands. The entries are written from each distribution's documented commands; try a new one
with `gorun check` (a dry run) before the first real run.

The web UI has the same: **Library** adds an entry to the open Gorunfile, and **Gorunfiles →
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
- **warning**: a server tagged with one distribution family (`redhat`, `debian`, ...) or with a
  `distro` that runs a task using another family's tools, such as `apt-get` on a `redhat` server,
  which would fail there, or a task with parts per distribution that has none for it; a task's
  `redhat` part (or another) using another family's tools; a command that needs root (`apt-get`, `systemctl`, `ufw` and the like) without
  `sudo = true`, a download piped into a shell, `retries` on a `rerun = "unsafe"` task without
  `retry_unsafe`, two servers that are the same host and user, and an empty bundle.
- **suggestion**: a task nothing uses, a task with no check (it runs every time), no verify, or no
  `rerun` setting.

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

Open it from the picker's **History** tab (**ctrl+h**), or with `gorun history`:

![the History tab listing recent runs](screenshot-history.png)

Press **enter** to open a run, then expand a server to see its tasks, slowest first. Expand a task
to see exactly what ran:

![a run's details with a multi-line command expanded](screenshot-history-run.png)

| Key | Does |
|---|---|
| j / k, ↑ / ↓ | move |
| enter, l | open a run; expand a server or task |
| tab, L / H | move between the servers and tasks and the details |
| / | filter the runs, or an opened run's servers and tasks |
| y | copy the task's command to the clipboard |
| d | delete the run |
| t | keep only the N most recent runs (asks for N) |
| esc, q | clear the filter, then go back |
| ?, ctrl+k | show all shortcuts |

**Where it's stored:** a SQLite file: `GORUN_DB_PATH` when it is set (created if it doesn't exist
yet), otherwise `~/.gorun/gorun.db`. A `gorun.db` in the folder you run from is not used.

**Postgres or MySQL instead:** set `GORUN_DB_PATH` to a `postgres://` or `mysql://` URL, and a team
shares one history. See [where gorun keeps its history](storage.md) for setting one up.

The [web UI](web.md#history) shows the same history at `http://localhost:8080/history`, from the
same database. Programs built on the gorun library can save their runs
to the same database with the [history package](history.md), so they show up here too.
