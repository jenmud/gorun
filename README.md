# Gorun

<p align="center"><img src="docs/gorun-gopher.png" alt="The gorun gopher, holding a laptop and a terminal" width="260"></p>

[![Go Reference](https://pkg.go.dev/badge/github.com/jenmud/gorun.svg)](https://pkg.go.dev/github.com/jenmud/gorun)
[![XERJ Corpus Hub contributor](https://hub.xerj.org/contributors/jenmud/badge.svg)](https://hub.xerj.org/contributors/jenmud)

**Look after all your servers from one screen.** Install updates, set up software and ship releases
on every Linux server at once: tick the servers, press Run, and watch each one finish.

One program on your machine, and SSH. Nothing to install on the servers. Free and open source.

![gorun's web page after a run on 42 made-up servers, one of them failing on purpose](docs/screenshot-web.jpg)

- **[Install](#install)** and the **[quick start](#quick-start)**, in the browser or a terminal
- **[gorun or Ansible?](#gorun-or-ansible)**: when to pick which, and using both
- **[Website](https://go-run.dev)**, with short **[videos](https://go-run.dev/videos)** and a
  playground to try gorun in your browser
- **[Tutorial](docs/tutorial.md)** and the rest of the **[documentation](#documentation)**

> [!WARNING]
> **Use at your own risk.** gorun runs commands on your servers, often as root. It comes with no
> warranty of any kind (see the [MIT license](LICENSE)). Read your Gorunfiles and try them on
> non-production servers first.

## What you get

- **A web page for everything.** `gorun web` adds servers and tasks, runs them, schedules them and
  keeps the history. It works on a phone too.
- **No surprises.** You pick the servers and tasks. A dry run shows which tasks would run, and
  changes nothing.
- **Failures you can fix.** See which server failed and what it said, with a likely fix for common
  errors, and run it again on just those servers.
- **Every server at once.** One failing server never stops the others.
- **Only what's needed.** A task with a check skips servers where the work is already done.
- **Ready-made tasks.** Packages, services, Docker, firewall ports, automatic updates and more, for
  Ubuntu, Debian, Red Hat, Alpine and Arch families.
- **A memory.** Every run is saved: who started it, what ran, what it printed.

## gorun or Ansible?

Both work on your servers over SSH. Ansible can manage almost anything, once you have learned it.
gorun does the everyday jobs with much less to learn.

| | gorun | Ansible |
|---|---|---|
| To get going | install one program, open its web page | install Python and Ansible, write an inventory and a playbook |
| Tasks are | ready-made, or the shell commands you already know | modules, in YAML playbooks |
| On your servers | nothing to install | Python, for most modules |
| Web page, schedules, history | built in | separate programs, such as AWX or Semaphore |
| When a run fails | a likely fix for common errors, and a button to run it again there | the error, and `--limit` to run it again there |

**Choose Ansible** for Windows servers or network devices, server lists read from a cloud, encrypted
secrets kept in git with your code, or modules that work out for themselves what to change: in gorun, your
own tasks need a check you write. gorun also needs `sudo` to work without a password.

**Or use both.** gorun can run the playbooks you have, which gives them a Run button, a schedule and
a history:

```toml
[tasks.site]
description = "Run our existing playbook"
local = true  # on the machine gorun and Ansible are on
cmd = "ansible-playbook -i inventory.ini site.yml"

[servers.hosts.this-machine]
tasks = ["site"]
```

[The full comparison](https://go-run.dev/ansible) does the same job in both.

## How it works

Tasks are shell commands, kept with your servers in one **Gorunfile**. The web page writes it for
you, or you can write it yourself:

```toml
[tasks.update]
cmd = "apt-get update && apt-get upgrade -y"
sudo = true

[tasks.nginx]
check = "dpkg -s nginx"                       # exit 0: already installed, so skip it
cmd = "apt-get install -y nginx"
verify = "systemctl is-active nginx"          # non-zero: the install didn't take, so fail
sudo = true

[servers]
tasks = ["update", "nginx"]

[servers.hosts.web-1]
hostname = "web-1.example.com"
    [servers.hosts.web-1.ssh]
    username = "ubuntu"
```

Run it again and `nginx` shows as *unchanged* on every server that already has it. `gorun web` keeps
Gorunfiles in its database, with every version; or keep yours as a file in git, for the terminal and
CI.

When you need more:

| To | Use |
|---|---|
| skip work that's done, and prove a change took | [checks and verify](docs/gorunfile.md#checks-run-only-when-needed) |
| run tasks every night, or once at a set time | [schedules](docs/schedules.md) |
| start a run from a git push, or post results to Slack or Teams | [webhooks](docs/integrations.md#webhooks) |
| send files and folders, and watch each upload | [copies](docs/gorunfile.md#copying-files), and the [big upload recipe](recipes/07-big-upload/README.md) |
| run one task on different distributions | [a part for each](docs/gorunfile.md#servers-with-different-distributions) |
| make each server's commands a little different | [templates](docs/gorunfile.md#templates) |
| keep passwords, tokens and keys encrypted, out of the file | [secrets](docs/gorunfile.md#passwords-tokens-and-keys) |
| share tasks between Gorunfiles, pinned to a version | [a git task library](recipes/06-task-library/README.md) |
| organise many servers and tasks | [groups and tags](docs/gorunfile.md#server-groups-and-tags), [bundles](docs/gorunfile.md#bundles), [includes](docs/gorunfile.md#splitting-a-large-gorunfile) |
| share one history across a team | [Postgres or MySQL](docs/storage.md) |
| ask why a run failed, or have small tasks written | [the assistant](docs/web.md#assistant), experimental |
| read every command as a plain script | `gorun dump-tasks ./tasks` |

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/jenmud/gorun/master/scripts/install.sh | sh
```

It goes in `~/.local/bin`. If your shell then says `gorun: command not found`, that folder isn't on
your `PATH`: the script prints the line that adds it.

Or download a binary from the [releases](https://github.com/jenmud/gorun/releases), or build it
yourself with `go build -o gorun ./cmd`.

On Linux, the web UI's built-in assistant model needs the libffi 8 library (`libffi.so.8`), which
most current distributions already have; the assistant says so if it is missing. Install it with
`apt install libffi8` (Debian 12, Ubuntu 22.04 and newer), `dnf install libffi`, or
`apk add libffi`, or point the assistant at a model server with `GORUN_LLM_URL`. Everything else
in gorun works without it. The Docker image includes it.

<details>
<summary>Two builds: instrumented (default) and standard</summary>

The install script installs the **instrumented** build, which adds
[OpenTelemetry](docs/integrations.md#logs-and-opentelemetry) support. It does nothing until you
set an `OTEL_*` endpoint. For the **standard** build without it:

```bash
curl -fsSL https://raw.githubusercontent.com/jenmud/gorun/master/scripts/install.sh | INSTALL_VARIANTS=1 sh
```

The instrumented build is published for Linux x86-64; on other machines the script installs the
standard build, which is published for Linux and macOS on x86-64 and arm64. Either way it
installs the latest release (`VERSION=v0.31.0` picks another), and `gorun version` says which.
Only when there is no prebuilt binary for the machine does it build from source, with Go.

</details>

## Quick start

### In the browser

```bash
gorun web  # open http://localhost:8080; the first start prints admin's password
```

1. Open **Users** and add yourself: running tasks needs a signed-in user.
2. Open **Set up → Get started**. It adds your first server, checks gorun can reach it, and runs
   a harmless sample task.
3. Add tasks from the **Library**, tick servers on **Run**, and watch them on **Live**.

Everything is saved in gorun's own database, every version of it. See [the web UI](docs/web.md).

### From a terminal or CI

The same Gorunfile works as a file, for the terminal picker, scripts, CI and git:

```bash
gorun init         # asks for your servers, checks it can log in, offers starting tasks
gorun              # pick what to run: space selects, enter runs
gorun run          # or run everything, without the picker
gorun run deploy   # or one task or bundle, with what it depends on
gorun check        # dry run: which tasks would run, changing nothing
gorun why          # after a failed run: what failed, and the likely fix
```

Each command uses `./Gorunfile`, or the nearest one in a parent folder; `-f` names another.
`gorun help` lists the commands. A mistyped name never runs a guess: gorun stops and names the
closest ones.

`gorun init` logs in to each server as you add it and shows the fix for any it can't reach, so the
Gorunfile it writes works on the first run. To start from a file that documents every option
instead, `gorun init --example > Gorunfile`. That file runs on your own machine, and documents every option in comments. Its tasks are
marked `local = true`: a server without SSH settings runs only those, and every other task runs
only over SSH. To run on a real server, add one with an `ssh` table, and remove `local = true`
from the tasks it should run:

```toml
[servers.hosts.web-01]
hostname = "web-01.example.com"
    [servers.hosts.web-01.ssh]
    username = "deploy"
    identityfile = "~/.ssh/id_ed25519"
```

Then check what it will run with `gorun list servers`.

```bash
gorun dump-tasks ./tasks  # write each task as a runnable shell file
```

**Next:** the [tutorial](docs/tutorial.md) builds up a real deployment one step at a time.

## Use it from Go

Everything gorun does is in the `gorun` package, so your own tools can run Gorunfiles and follow
every step through progress events:

```bash
go get github.com/jenmud/gorun@latest
```

```go
var cfg gorun.Config
if err := cfg.LoadFile("Gorunfile"); err != nil {
	log.Fatal(err)
}
cfg.OnEvent = func(event any) { // called from one goroutine per server
	if ev, ok := event.(gorun.TaskEvent); ok && ev.State != gorun.TaskRunning {
		fmt.Printf("%s: %s %s, exit %d\n", ev.Server, ev.Task, ev.State, ev.ExitCode) // done, unchanged, failed…
	}
}
err := cfg.Run(context.Background())
```

Set `cfg.CheckOnly` for a dry run, or `cfg.Force` to skip the checks. A task's event carries its
check's and verify's results in `ev.Check` and `ev.Verify`.

To save runs, set `Config.Recorder`. The `history` package's store is a recorder that writes to
the same database as the CLI and web UI, so your program's runs show up there too, and it reads
them back:

```go
h, _ := history.Open(history.DefaultPath())
cfg.Recorder = h       // saves every event; OnEvent stays free for your own handler
runs, _ := h.Runs(ctx) // newest first; also Run, Task, Delete and Keep
```

Any type with a `Record(event any)` method is a `gorun.Recorder`, so runs can go to your own
database, a log or a queue instead.

[`examples/`](examples/README.md) has two complete apps built this way: **servicedeck**, a web app
that manages services across a fleet with live progress in the browser, and **rollout**, a CLI
that draws its own progress bars. The events and the rest of the API are in
[Integrations](docs/integrations.md#using-gorun-as-a-go-library) and on
[pkg.go.dev](https://pkg.go.dev/github.com/jenmud/gorun).

## Documentation

| Read | To |
|---|---|
| [Website](https://go-run.dev) | an overview of gorun, with the docs and a playground to try a Gorunfile in your browser |
| [Videos](https://go-run.dev/videos) | watch it first: what gorun is, when to use it, and five new Ubuntu servers set up from one file |
| [Tutorial](docs/tutorial.md) | learn gorun step by step, from hello world to a full deployment |
| [The Gorunfile](docs/gorunfile.md) | understand every option: tasks, copies, secrets, servers, bundles, groups |
| [Schedules](docs/schedules.md) | run a task or bundle on a cron pattern or at a set time, in any time zone |
| [Running gorun](docs/running.md) | use the picker, the live view, filters, CI mode and the history |
| [The web UI](docs/web.md) | use `gorun web`: run, browse, add and edit tasks, bundles and schedules, and read the history |
| [Storage](docs/storage.md) | keep the history in SQLite (the default), Postgres or MySQL, with a Postgres walkthrough |
| [Recording runs](docs/history.md) | keep runs in SQLite, Postgres or MySQL, or your own recorder, and what each event carries |
| [Integrations](docs/integrations.md) | use the web UI, OpenTelemetry, NATS events, the Go library and shell completion |
| [Reference](docs/reference.md) | look up any flag, Gorunfile key, environment variable or shortcut |
| [Questions](docs/faq.md) | find quick answers: installing, CI, events, security, Docker and the assistant |
| [Recipes](recipes/README.md) | try bigger examples against a lab of a hundred SSH servers |
| [Examples](examples/README.md) | build your own tools on the Go library: a web app and a CLI with live progress |

## Development

```bash
make test                     # run the tests
make build                    # build the standard and instrumented binaries
make up                       # start the example lab: a hundred SSH servers and NATS
gorun run -f recipes/Gorunfile  # run the lab starter
make web-dev                  # the web UI with live reload
make examples                 # vet and build the library examples
```

The terminal screenshots are made by [`docs/screenshots/capture.sh`](docs/screenshots/capture.sh);
run it again after changing the UI. The web dashboard screenshots are taken by hand.
