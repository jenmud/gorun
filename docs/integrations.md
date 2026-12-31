# Integrations

**Contents**

- [Web UI](#web-ui)
- [Webhooks](#webhooks)
- [Logs and OpenTelemetry](#logs-and-opentelemetry)
- [Who ran it, and where](#who-ran-it-and-where)
- [Events (NATS)](#events-nats)
- [Using gorun as a Go library](#using-gorun-as-a-go-library)
- [Shell completion](#shell-completion)

## Web UI

`gorun web` runs a web service with pages for the Run picker, tasks, bundles, schedules,
history, config and an assistant: a chat with a language model, run inside gorun, that explains
runs and writes tasks. It starts its own NATS server when none is running, and it fires the
[schedules](schedules.md) while it runs. The full guide, with examples and walkthroughs, is in
[The web UI](web.md).

> **Set a login.** The web UI listens on all interfaces by default. Add users on its Users page,
> or set `GORUN_ADMIN_PASSWORD`, so only they can change things (see [signing in](web.md#signing-in)), keep it on a trusted
> network, or bind it to `127.0.0.1` and reach it over an SSH tunnel.

## Webhooks

The web UI's **Webhooks** page (`/webhooks`, linked in the header) has two kinds: tokens that
start runs when something calls gorun, and URLs gorun posts to when runs start, fail, finish or
change something. Both are kept in the history database.

### Start a run with a token

**Add a token** makes a token for `POST /hooks/<token>`. A git push, a CI pipeline or an alert
can then start a run without anyone signing in. Making a token needs a signed-in user, as
running tasks does. The token is shown once: gorun keeps only its SHA-256 hash, so copy it then.
**Revoke** stops it at once.

Each token is limited to what it was made for:

- **Servers**: the servers it may run on. Empty means any. A call that names another server
  gets `403`.
- **Gorunfiles**, when the Gorunfiles are kept in the history database: the ones it may run.
  None ticked means any.
- **Runs**: tie it to tasks, a bundle or a schedule, and a call can't ask for anything else.
  Left as **Runs what the call asks for**, the call picks, and with nothing picked each server
  runs its own task list.

```bash
# the token's own target, on every server it may use
curl -X POST https://gorun.example.com/hooks/gorun_xxxxxxxx

# pick what to run, in the query string or a JSON body
curl -X POST "https://gorun.example.com/hooks/gorun_xxxxxxxx?bundle=deploy&server=web-1&server=web-2"
curl -X POST https://gorun.example.com/hooks/gorun_xxxxxxxx \
  -H 'Content-Type: application/json' \
  -d '{"schedule": "nightly", "servers": ["web-1"], "check": true}'
```

| Field | Query string | What it does |
|---|---|---|
| `gorunfile` | `gorunfile=` | the stored Gorunfile to run; default: the token's only one, else the open one |
| `tasks` | `task=` (repeat) | run these tasks |
| `bundle` | `bundle=` | run this bundle |
| `schedule` | `schedule=` | run this schedule's target, as the schedule does when it fires |
| `servers` | `server=` (repeat) | run on these servers; default: every server the token may use |
| `check` | `check=1` | check only: nothing changes |
| `force` | `force=1` | run every task, even when its check says there is nothing to do |

Fields gorun doesn't know are ignored, so GitHub's or GitLab's own webhook payload can be posted
as it is: point the repository's webhook at the URL and tie the token to the deploy bundle.

The answer is `202` with the run's id, servers, tasks and a link to it, or an error:

```json
{"run_id": "hook-4242-1797372417987723168", "servers": ["web-1"], "tasks": ["deploy"],
 "url": "https://gorun.example.com/history/hook-4242-1797372417987723168"}
```

Every call with a known token is listed under **Recent calls**, refused ones too, with where it
came from and why. Its run shows in History and Stats as started by `webhook`, with a
`webhook=<token name>` label. Runs started by a token reach the history even without NATS.

### Post to Slack, Discord, Teams or any URL

**Add a webhook** names a URL, a format and the events to post on:

- **started**: a run started.
- **finished**: any run ended.
- **failed**: a run failed.
- **changed**: a run's tasks changed something (not a check-only run).

A finished run is posted once to each webhook that asked for any event that fits it, named for
the most specific: `failed`, then `changed`, then `finished`. gorun posts about every run it
sees, from the web UI, a token, a schedule, or the terminal over NATS. With several `gorun web`
services on the same NATS, each one posts.

A bundle with [`watch = true`](gorunfile.md#know-when-a-server-has-changed) adds one more, **outdated**, when
the regular check finds a server that newly needs a change: *web-2 needs 2 changes (Copy site files, Open the
firewall)*. Every webhook gets it, whichever events it asked for. That check never posts the other
events, so a day when all is well, or when a server can't be reached, sends nothing; Live shows those.

The formats:

- **JSON**, for any URL: `{"event", "text", "sent_at", "run": {...}}`, where `run` has the
  run's `id`, `title`, `url`, `gorunfile`, `schedule`, `trigger`, `started_by`, `labels`,
  `servers`, `check_only`, `finished`, `success`, `total_tasks`, `changed`, `unchanged`,
  `failed`, `skipped`, `duration_seconds`, `started_at`, `finished_at` and up to ten
  `failures` (`server`, `task`, `error`). An `outdated` post has `outdated`, each server with its `tasks`
  to change.
- **Slack**: an incoming webhook's `{"text": ...}`, with a link to the run.
- **Discord**: a webhook's `content` and an embed coloured by the event.
- **Microsoft Teams**: a card with the run's name, coloured by the event, what happened, and a **View run**
  button.

To post to a Teams channel or chat:

1. In Teams, open **Workflows** and pick **Send webhook alerts to a channel**, or **to a chat**. Not the ones
   *from specific people* or *from people in an org*: they want a Microsoft sign-in, which gorun doesn't have.
2. Choose the team and channel, or the chat, save it, and copy the webhook URL it shows.
3. In gorun, paste it under **Add a webhook**, pick **Microsoft Teams** and the events, and press **Add webhook**.
4. Press **Send a test** and look for the card in Teams. Teams answers `202` before the workflow has posted
   anything, so `202` alone doesn't prove it arrived. If no card comes, check that the format is Microsoft
   Teams, then look at the workflow's run history in Workflows.

Teams' older addresses, on `webhook.office.com`, stopped working when Microsoft retired them in May 2026, so
gorun refuses them.

Every post has `X-Gorun-Event`, and, when the webhook has a secret, `X-Gorun-Signature-256:
sha256=<hex>`: the HMAC-SHA256 of the body with the secret, as GitHub signs its webhooks. Leave
the secret empty to have one made; it is shown once. gorun keeps the secret and the URL
[encrypted](storage.md#the-key-for-saved-secrets). Check it before trusting a post:

```python
import hmac, hashlib
expected = "sha256=" + hmac.new(secret.encode(), body, hashlib.sha256).hexdigest()
ok = hmac.compare_digest(expected, request.headers["X-Gorun-Signature-256"])
```

A post that gets no answer, a `5xx` or a `429` is tried again twice more; the page shows the last
status. **Send a test** posts a sample run at once. Links to runs use `GORUN_PUBLIC_URL` when it
is set, otherwise the address the webhook was added from.

## Logs and OpenTelemetry

gorun's own log messages go to `~/.gorun/gorun.log` (or `GORUN_LOG_FILE`), not the terminal. The
file is appended to on every run, and server and task lines carry the run's `gorun_uuid`. When a
plain-mode run fails, the error message includes the path.

The **instrumented build** (the default from the install script) adds OpenTelemetry traces,
metrics and logs, but only exports what you configure. With no OTLP endpoint or exporter set,
everything is off, so a run without a collector never tries to connect anywhere:

```bash
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318 gorun                   # every signal
OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=http://collector:4318/v1/traces gorun  # traces only
OTEL_TRACES_EXPORTER=console gorun run --plain                            # spans to the log file
```

Each signal is configured on its own. `GORUN_NAME` is the service name unless `OTEL_SERVICE_NAME`
is set. The standard build has no OpenTelemetry.

gorun sends what is still buffered before it exits, so a one-shot `gorun run` run shows up with its
whole trace, and its last logs and metrics aren't lost.

Every log line the log file gets is also sent as an OpenTelemetry log record, with the trace and
span it belongs to, so a trace in Grafana links to its logs. The record's attributes are the log
line's: the task's `name`, `exitcode` and `reason`, and the run's `gorun_uuid`.

Each run is one trace. Its `gorun.run` span carries the run's [origin](#who-ran-it-and-where),
and each server's `server.run` span is a child of it.

## Who ran it, and where

Every run records who started it, on which machine, and with what. The live dashboard shows it on
each run, as does the history in the web UI and the terminal. It is sent on the
`process_started` event as `origin`, and on the run's OpenTelemetry trace.

| Recorded | Event field | Trace attribute |
|---|---|---|
| the user gorun runs as, and their id | `user`, `uid` | `user.name`, `user.id` |
| the machine, its OS and CPU, gorun's process id | `hostname`, `os`, `arch`, `pid` | `host.name`, `os.type`, `host.arch`, `process.pid` |
| gorun's version | `version` | `gorun.version` |
| how the run started: `cli` (`gorun run --plain`), `tui`, `web`, `schedule`, `watch` (the regular check of watched bundles), or `library` for a program built on gorun | `trigger` | `gorun.trigger` |
| the directory gorun ran in, the Gorunfile, and gorun's command line | `workdir`, `gorunfile`, `command` | `process.working_directory`, `gorun.gorunfile`, `process.command_line` |
| the address the user is logged in from, when gorun runs in an SSH session | `ssh_client` | `gorun.ssh_client` |
| for a web run, the browser's address, and the user an auth proxy says is signed in | `client`, `web_user` | `client.address`, `gorun.web_user` |
| the CI system, who started the job, and a link to it | `ci`, `ci_user`, `ci_url` | `cicd.system`, `gorun.ci.user`, `cicd.pipeline.run.url.full` |
| the git commit and branch of the Gorunfile's repository, whether it had uncommitted changes, and its remote | `git.commit`, `git.branch`, `git.dirty`, `git.remote` | `vcs.ref.head.revision`, `vcs.ref.head.name`, `gorun.git.dirty`, `vcs.repository.url.full` |
| your own labels | `labels` | `gorun.label.<key>` |

The `gorun.run` span also has `gorun.run.id`, `gorun.title`, `gorun.schedule`, `gorun.check_only`,
`gorun.force`, and when the run ends, `gorun.tasks.total`, `.failed`, `.skipped` and `.unchanged`.
Each `server.run` span repeats the run id, title, user, host, trigger, version, commit and labels,
so you can search servers' spans by who ran them.

Add your own labels with `GORUN_LABELS`, for example the change ticket a run is for:

```bash
GORUN_LABELS="ticket=CHG-42,team=ops" gorun run
```

- **CI.** GitHub Actions, GitLab CI, Jenkins, Buildkite and CircleCI are recognised by the
  variables they set; any other system that sets `CI` shows as `ci`.
- **Git.** gorun asks `git` about the folder the Gorunfile is in, and gives up after 2 seconds.
  A password or token in the remote's URL is never recorded.
- **The web UI's user.** Running tasks from the web UI needs a signed-in user, recorded as the
  run's web user (`gorun.web_user` and `enduser.id`); its user is the account the web server runs
  as. See [signing in](web.md#signing-in). Behind an auth proxy, gorun reads `X-Forwarded-User`,
  `X-Auth-Request-User` or `Remote-User` for the users `GORUN_ADMINS` and `GORUN_PROXY_USERS`
  list. Those headers are only as trustworthy as the proxy, so don't let browsers reach gorun
  directly.
- **Scheduled runs** have no web user: their trigger is `schedule`, with the schedule's name, and
  their user is the account `gorun web` runs as. On the servers, tasks run as the SSH user the
  Gorunfile gives each server, and as root with `sudo = true`, as every run does.
- **Programs built on gorun** can set fields on `Config.Origin` before `Run` (a version, a
  trigger, labels). `Run` fills in the rest.

## Events (NATS)

When a [NATS](https://nats.io) server is reachable, gorun publishes each run's events to it, as
JSON on `gorun.events` (or `GORUN_EVENT_TOPIC`); the web UI's live dashboard uses them. Without
NATS gorun runs as normal. Set `GORUN_SKIP_NATS=1` to not try at all.

**`gorun web` starts its own NATS server** when none is running at `nats://127.0.0.1:4222`, so
the live view and history work with no setup. Its settings come from a
[NATS server config](https://docs.nats.io/running-a-nats-service/configuration) file named by
`GORUN_NATS_SERVER_CONFIG` (a leading `~/` is your home folder); the file overrides the defaults
it sets, and a host or port it leaves out falls back to `127.0.0.1:4222`. A file that doesn't exist
is logged as a warning, and the server starts with the defaults:

```conf
# nats.conf: listen on the LAN so other machines can publish to this web service
host: "0.0.0.0"
port: 4222
```

If `GORUN_NATS_CLIENT_URL` names a server that answers, it is used and nothing is started. If it
names this machine (`localhost` or a loopback address) and nothing answers there, the embedded
server starts at that address. A server on another machine that doesn't answer is reported, and
NATS is off until it does. The
embedded server stops when `gorun web` exits, so other gorun processes that use it stop with it.
In the web UI, the **live** dot in the header shows whether it is connected (hover it for the mode and address), and **Set up → Settings** has the details.

```bash
make up    # starts the example lab, including a NATS server (see ../recipes/docker-compose.yml)
```

Every event has a `type` and the run's `gorun_uuid`:

| Type | Sent | Fields |
|---|---|---|
| `process_started` | when a run starts | `title`, `servers`, `started_at`, `hostname`, `pid`, `schedule` (when a schedule started it), `check_only`, `origin` ([who ran it, and where](#who-ran-it-and-where)) |
| `plan` | per server, before it starts | `server`, `address`, `tasks`, `task_meta` |
| `task` | every task state change | `server`, `task`, `state`, `command`, `stdout`, `stderr`, `exit_code`, `duration`, `started_at` (once it has started), `attempt`, `attempts`, `phase`, `check`, `verify` |
| `server_error` | a server couldn't run (e.g. SSH failed) | `server` |
| `copy_progress` | while a task copies a file or directory, at most 4 times a second | `server`, `task`, `file`, `bytes`, `total`, `percent`, `bytes_per_second`, `elapsed`, `done` |
| `process_finished` | when the run ends | `success`, `duration`, `total_tasks`, `failed`, `skipped`, `finished_at` |

`command` is the command as written, with templates rendered. Events are published synchronously,
so short runs don't lose any. The connection is configured with the `GORUN_NATS_CLIENT_*`
[variables](reference.md#environment-variables).

## Using gorun as a Go library

The CLI and TUI live under `cmd`; the rest is the `gorun` package. Load a Gorunfile, select
servers and tasks the way the command-line flags do, and get every event as it happens:

```bash
go get github.com/jenmud/gorun
```

```go
f, err := os.Open("recipes/04-dev-server/Gorunfile")
if err != nil {
	log.Fatal(err)
}
defer f.Close()

var cfg gorun.Config
if err := cfg.Load(f); err != nil {
	log.Fatal(err)
}
cfg.ResolvePaths(filepath.Dir(f.Name())) // relative paths are relative to the Gorunfile

// the same as `gorun run baseline -t web`
servers, err := cfg.SelectServers(gorun.ServerFilter{Tags: []string{"web"}})
if err != nil {
	log.Fatal(err)
}
tasks, err := cfg.ExpandTaskPatterns("@baseline")
if err != nil {
	log.Fatal(err)
}
for i := range servers {
	servers[i].TaskNames = tasks
}

cfg.OnEvent = func(event any) {
	if ev, ok := event.(gorun.TaskEvent); ok && ev.State != gorun.TaskRunning {
		fmt.Printf("%s: %s exit %d\n", ev.Server, ev.Task, ev.ExitCode)
	}
}

if err := cfg.Run(context.Background(), servers...); err != nil {
	log.Fatal(err)
}
```

To use [saved secrets](gorunfile.md#passwords-tokens-and-keys), set `cfg.Secrets` before loading. The
`history` package's `Store` (see [History](#history)) reads the ones `gorun secret` and the web UI save;
any `func(name string) (value string, found bool, err error)` works, such as one that asks a vault.
Without it, `$NAME` comes from the environment only.

```go
h, err := history.Open(history.DefaultPath())
if err != nil {
	log.Fatal(err)
}
defer h.Close()

cfg.Secrets = h.Secret // before cfg.Load
```

`ServersPipeline` returns every server's resolved task list, and `RunTask` runs a single task
(with its dependencies) on some or all servers. `AllServers` returns every configured server,
`LocalServer` (and the package-level `gorun.LocalServer`) give a server that runs on this
machine, and `RunLocal` runs tasks locally without needing an SSH server. `NewLocalTaskExec`
creates task executors that run locally, and `Server.IsLocal` reports whether a server has no SSH.

`Config.Encode(w)` writes a config back out as a Gorunfile, and `Config.Marshal()` returns the
same bytes: the inverse of `Load`, for a program that builds a config in code, or loads a task
library and adds its own servers, and wants the Gorunfile to show, save or diff. It writes the
settings, `[vars]`, `[envvars]`, `[ssh]`, every task, bundle, server group and `[[schedule]]`, then
a `[servers.hosts.<name>]` table for each entry in `Config.Servers`, in that order. Map keys are
sorted and empty values left out, so the same config always gives the same bytes. Values are
written exactly as they are: templates, `$VAR` references and passwords are not filled in,
expanded or hidden. Fields a Gorunfile has no key for (`Path`, `OnEvent`, a server's resolved
`Tasks`, ...) are not written, and an include is not kept: a loaded config is written as one file
holding everything it read.

```go
cfg.Servers = append(cfg.Servers, gorun.Server{Name: "web-01", Hostname: "10.0.0.1",
	SSH: gorun.SSH{User: "deploy"}, TaskNames: []string{"@baseline"}})
data, err := cfg.Marshal() // the Gorunfile text
if err != nil {
	log.Fatal(err)
}
var run gorun.Config // run what the text says
if err := run.Load(bytes.NewReader(data)); err != nil {
	log.Fatal(err)
}
```

A server added to a loaded config isn't composed with its groups and the global vars until the
config is loaded again, so load the encoded text to run exactly what it says. A server read by
`LoadFile` is composed already, so its group and global values are written on the server too;
loading that output gives the same config, unless a `raw = true` layer left `{{` in a value the
server's own, templated, vars then hold.

A local server runs only tasks marked [`local = true`](gorunfile.md#local-only-tasks), and every
other task runs only over SSH. This holds for `Run`, `RunLocal` and the pipelines
(`ServersPipeline`, `ServerPipeline`): tasks of the wrong kind, and tasks that depend on them, are
dropped. `RunTask` returns an error when none of its servers can run the task.

`Config.OnEvent` receives the [events](#events-nats) as Go values, not JSON:
`ProcessStartedEvent`, a `PlanEvent` per server, a `TaskEvent` for every change of a task's
state (`TaskRunning`, `TaskDone`, `TaskFailed`, `TaskSkipped`; `Attempt` counts retries), a
`CopyProgressEvent` while a task uploads a file or directory, a `ServerErrorEvent` when a server
can't run, and `ProcessFinishedEvent` at the end. See [the events](history.md#the-events) for every
field. It's called from
one goroutine per server, so guard what it updates with a mutex.

Task logs go to stdout unless you call `gorun.SetLogOutput`, for example with
`gorun.OpenLogFile(gorun.LogFilePath())` for gorun's own log file. A program that draws on the
terminal needs this.

**Examples:** [`examples/servicedeck`](../examples/servicedeck) is a web app that manages services
across a fleet and streams every server's progress to the browser;
[`examples/rollout`](../examples/rollout) is a CLI that draws its own progress bars. See
[examples/README.md](../examples/README.md).

### History

The library doesn't save runs by itself: it hands every event to `Config.Recorder`, a
`gorun.Recorder` with one method, `Record(event any)`. Use the built-in implementation in
the `history` package, or implement the interface yourself. [Recording runs](history.md) has the
order of a run's events, every field, and a complete recorder. It
writes to the same SQLite database as the CLI and the web UI, so runs from your program show in
`gorun history` and `gorun web` too, and it reads them back so you can show history without the
web UI. The CLI and the web UI record their own runs through the same interface.

```go
h, err := history.Open(history.DefaultPath()) // GORUN_DB_PATH, or ~/.gorun/gorun.db
if err != nil {
	log.Fatal(err)
}
defer h.Close()

cfg.Recorder = h        // save every event
cfg.OnEvent = myHandler // still gets every event, for your own progress display
err = cfg.Run(ctx)

runs, _ := h.Runs(ctx)                           // newest first
detail, _ := h.Run(ctx, runs[0].ID)              // servers and tasks
task, _ := h.Task(ctx, runs[0].ID, "web-01", "deploy") // command, stdout, stderr, exit code
_ = h.Delete(ctx, runs[0].ID)                    // one run
_ = h.Keep(ctx, 50)                              // only the newest 50
```

`Run` and `Task` return an error wrapping `history.ErrNotFound` when nothing was saved under that
name. A `Task`'s `State` holds a `gorun.TaskState` value.

To keep runs somewhere else, write your own recorder. `Record` is called from one goroutine per
server, so it must be safe for concurrent use:

```go
cfg.Recorder = gorun.RecorderFunc(func(event any) {
	if ev, ok := event.(gorun.ProcessFinishedEvent); ok {
		metrics.RunFinished(ev.Success, ev.Duration) // your own store, queue or metrics
	}
})
```

### Schedules

`gorun.NewScheduler` fires a config's `[[schedule]]` tables. It does nothing until `Start`, so
calling it is how a program opts in. `Pause`, `Resume`, `Skip` and `Status` control each schedule,
and every decision goes to the callback. State is in memory: pauses and skips are lost when the
process exits. See [schedules](schedules.md).

## Shell completion

gorun completes its commands, options, and the task, bundle, server, tag and group names of the
Gorunfile it would use. Add one line to your shell's startup file:

```bash
source <(gorun completion bash)  # ~/.bashrc
source <(gorun completion zsh)   # ~/.zshrc
gorun completion fish | source   # ~/.config/fish/config.fish
```

`gorun run <tab>` offers the tasks and bundles, `-s <tab>` the servers, `-g` the groups, `-t` the
tags, `gorun list <tab>` what it lists and `gorun add <tab>` the task library. The scripts ask
`gorun __complete <kind>` for the names, which reads the Gorunfile (or the one `-f` names).

