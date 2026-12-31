# Reference

Everything on one page. For explanations, see [the Gorunfile](gorunfile.md) and
[running gorun](running.md).

**Contents**

- [Command line](#command-line)
- [Environment variables](#environment-variables)
- [Gorunfile keys](#gorunfile-keys)
- [Keyboard shortcuts](#keyboard-shortcuts)

## Command line

```
gorun [command] [arguments] [options]
```

gorun uses `./Gorunfile`, or the nearest `Gorunfile` in a parent folder, the way `make` finds a
Makefile; `-f PATH` names another. Options take one or two dashes and can go before or after the
arguments. `gorun help COMMAND` shows a command's options, and `gorun help --all` every one.

| Command | What it does |
|---|---|
| `gorun` | the picker: choose servers and tasks, then watch them run. Without a Gorunfile, it offers to write one; without a terminal, it prints the help |
| `gorun init [FILE]` | write a new Gorunfile (default `./Gorunfile`, never overwriting): in a terminal it asks for the servers and the login, logs in to each server to check it (showing the fix for any that fail), asks for starting tasks, and offers a dry run of what it wrote. `--title`, `--hosts 'web1=10.0.0.5,db=10.0.0.6:2222'`, `--user`, `--key`, `--add NAME` and `--distro` answer the questions. `--example` prints a Gorunfile that runs as-is and documents every option, and writes nothing |
| `gorun run [TASK\|BUNDLE...]` | run without the picker (scripts, CI and cron): the named tasks and bundles, with what they depend on, on every chosen server, or with no names each server's own tasks. The live view in a terminal, plain lines otherwise |
| `gorun check [TASK\|BUNDLE...]` | a dry run: only the [checks](gorunfile.md#checks-run-only-when-needed) run, and it reports which tasks would run |
| `gorun list [KIND]` | list the servers, tasks, bundles, groups and tags, or one `KIND` of them: `servers`, `tasks`, `bundles`, `groups` or `tags`. A collapsible tree in a terminal |
| `gorun doctor` | check the Gorunfile (its errors and warnings first), then each chosen server over SSH, changing nothing: it connects, who it logs in as, its distribution, passwordless sudo, free disk and the clock. `--no-ssh` checks only the Gorunfile, suggestions included (see [linting](running.md#linting-and-the-doctor)). Exits 1 when the Gorunfile has an error or a server fails |
| `gorun why` | explain the newest failed run of the Gorunfile (of any, when there is none here): what failed on which servers, the end of what it printed, a likely fix, what it held up, and the command that runs it again (see [why a run failed](running.md#why-a-run-failed)) |
| `gorun history` | browse past runs |
| `gorun secret [list\|set NAME\|rm NAME\|reset]` | save a password, token or key once, encrypted, and use it in a Gorunfile as `$NAME`: `set` asks for the value without showing it, or reads it from a pipe or file (`gorun secret set DEPLOY_KEY < key`), `list` shows the names and never a value, `rm` deletes one, and `reset` clears what can't be read once its key is lost (see [secrets](gorunfile.md#passwords-tokens-and-keys)) |
| `gorun web` | start the web service (web UI, scheduler and NATS) on the Gorunfile found here; with none, it keeps Gorunfiles in the history database. `--live` shows only the Live, Stats, History and Assistant pages, for runs started elsewhere |
| `gorun add [NAME[:VALUE]...]` | with no names, list the built-in task library: ready-made tasks for Ubuntu and Debian, RHEL and its rebuilds, Alpine and Arch, with the values each asks for. With names, write those entries' tasks into the Gorunfile, yours to change, such as `gorun add package:nginx`, `gorun add user:deploy` or `gorun add service:pkg=redis,svc=redis-server` (see [starting a task](running.md#starting-a-task)) |
| `gorun version` | print the version (also `--version`) |
| `gorun completion bash\|zsh\|fish` | print a [shell completion](integrations.md#shell-completion) script |
| `gorun help [COMMAND]` | the commands, or one command's options (also `-h`); `--all` shows every command and environment variable |

Less often needed, and left out of the short help:

| Command | What it does |
|---|---|
| `gorun update-includes` | look up every git include's ref again, update `Gorunfile.lock`, print the commits |
| `gorun dump-tasks DIR [TASK...]` | write each task as a runnable shell file in DIR |
| `gorun pull-model` | download the web UI assistant's llama.cpp and model now, into `GORUN_LLM_DIR`, instead of on its first question; prints where each is |

Options of `gorun`, `run`, `check`, `list` and `doctor`:

| Option | Description |
|---|---|
| `-f`, `--file PATH` | the Gorunfile, instead of the one gorun finds |
| `-s`, `--server NAME` | only this server; repeatable, globs allowed (`-s 'web-*'`) |
| `-x`, `--exclude NAME` | not this server; repeatable, globs allowed |
| `-t`, `--tag TAG` | only servers with this tag; repeatable, all must match |
| `-g`, `--group GROUP` | only servers in this group; repeatable, all must match |
| `-v` | list every task and its output (not `list` or `doctor`) |
| `--plain` | plain lines instead of the live view or tree (the default when stdout isn't a terminal) |
| `--parallel N` | at most N servers at a time; `0` means all (overrides `max_parallel`) |
| `--force` | run every task even when its check says there is nothing to do (`gorun` and `run`) |
| `--distro NAME` | with `init` and `add`: write tasks for one distribution only, or list only its library entries: `ubuntu`, `debian`, `rhel`, `rocky`, `alma`, `fedora`, `alpine`, `arch`, or `any` for all. Default: the family the Gorunfile's server tags name (as older Gorunfiles from `gorun init` have), else every distribution, each task with a part per family (the releases the library supports are listed under [running gorun](running.md#starting-a-gorunfile-and-the-task-library)) |

**Exit codes:** 0 when everything worked, 1 when a task failed (or `doctor` found a problem), 2
for a mistake on the command line, such as a task, server or command that doesn't exist. A name
that doesn't exist is never guessed: gorun stops and names the closest ones.

## Environment variables

They can also be set in a `.env` file in the current directory, which never overrides variables
already set.

| Variable | Default | Description |
|---|---|---|
| `GORUN_NAME` | `gorun` | name for OpenTelemetry and NATS |
| `GORUN_DB_PATH` | `~/.gorun/gorun.db` | history database: an SQLite file, or a `postgres://` or `mysql://` URL (see [storage](storage.md)) |
| `GORUN_SECRET_KEY_FILE` | `gorun-secret.key` beside the SQLite database, else in `~/.gorun` | the file with the key that encrypts saved secrets, webhooks and the assistant's API key. When set, the file must exist: `openssl rand -base64 32 > FILE` makes one (see [the key](storage.md#the-key-for-saved-secrets)) |
| `GORUN_CACHE_DIR` | `~/.cache/gorun` | where git includes are fetched and kept, and the folders `gorun web` writes an imported Gorunfile's files to |
| `GORUN_LOG_FILE` | `~/.gorun/gorun.log` | log file |
| `GORUN_ADDRESS` | `:8080` | web UI listen address |
| `GORUN_PUBLIC_URL` | unset | web UI: the address people reach it at, such as `https://gorun.example.com`, for the run links in webhook posts and token answers; unset, the address the request came to (see [webhooks](integrations.md#webhooks)) |
| `GORUN_ADMIN_PASSWORD` | unset | web UI: a password that signs in as `admin`, who may change everything; unset, and with no admin yet, `gorun web` generates one at its first start and prints it (see [signing in](web.md#signing-in)) |
| `GORUN_PROXY_USERS` | unset | web UI: comma-separated users an auth proxy names who are plain users (may run tasks and edit), or `*` for anyone it names; admins go in `GORUN_ADMINS` |
| `GORUN_ASSISTANT_CAPTURE` | unset | web UI: keep every assistant answer in the history database for training, as the Training data page's **Turn on** does (see [training data](web.md#training-data)) |
| `GORUN_ADMINS` | unset | web UI: comma-separated users an auth proxy in front of gorun names in `X-Forwarded-User`, `X-Auth-Request-User` or `Remote-User`, who are admins |
| `GORUN_EVENT_TOPIC` | `gorun.events` | NATS topic for events |
| `GORUN_SKIP_NATS` | unset | set to skip NATS |
| `GORUN_LABELS` | unset | your own labels for every run, e.g. `ticket=CHG-42,team=ops` (see [who ran it](integrations.md#who-ran-it-and-where)) |
| `GORUN_NATS_CLIENT_URL` | `nats://127.0.0.1:4222` | NATS server; `gorun web` starts its own there when it is on this machine and not running |
| `GORUN_NATS_CLIENT_NAME` | `GORUN_NAME` | NATS client name |
| `GORUN_NATS_CLIENT_ALLOW_RECONNECT` | `true` | reconnect automatically |
| `GORUN_NATS_CLIENT_RECONNECT_WAIT` | NATS default | wait between reconnects, e.g. `2s` |
| `GORUN_NATS_CLIENT_TIMEOUT` | NATS default | connection timeout, e.g. `5s` |
| `GORUN_NATS_SERVER_CONFIG` | none | NATS server config file for the server `gorun web` starts when none is running; see [integrations](integrations.md#events-nats) |
| `GORUN_LLM_CPU` | unset | `1` runs the built-in model on the CPU only, never offloading to a GPU. Use it when the GPU is virtual or software (such as a VM's emulated GPU), which llama.cpp counts as a GPU but is slower than the CPU |
| `GORUN_LLM_CONTEXT` | `16384` | tokens the built-in model holds at once: the chat, the Gorunfile and runs it is sent, and its reply. Each token takes about 150 KB of memory (2.4 GB at the default), on the GPU when the model runs there. A long chat keeps its older messages as short notes to fit; raise it for big Gorunfiles or runs, or questions with a lot of output |
| `GORUN_LLM_DIR` | `$GORUN_CACHE_DIR/llm` | where the built-in model and llama.cpp are kept, and downloaded to on first use or by `gorun pull-model` |
| `GORUN_LLM_URL` | unset | an OpenAI-compatible API for the web UI's assistant and task generator to use instead of the built-in model, such as `http://localhost:11434/v1` for Ollama, llama.cpp's `llama-server`, LM Studio or a hosted one; `https://api.anthropic.com` uses Claude (see [Claude](web.md#claude)); a provider an admin picks on the Assistant page wins over these three |
| `GORUN_LLM_MODEL` | gorun's Qwen3 4B | built in: a GGUF file's path or `https://` URL; with `GORUN_LLM_URL`: the model's name there (default `qwen3:4b-instruct`, or `claude-opus-5-5` for Claude) |
| `GORUN_LLM_API_KEY` | unset | sent as a bearer token, for hosted APIs; for Claude, the Anthropic API key (else `ANTHROPIC_API_KEY`) |

The instrumented build also honours the standard `OTEL_*` variables (see
[Logs and OpenTelemetry](integrations.md#logs-and-opentelemetry)).

## Gorunfile keys

`gorun init --example` prints a Gorunfile that documents every one of these in place.

**Top level**

| Key | Description |
|---|---|
| `title` | shown in the picker, the TUI and the history |
| `include` | list of files or globs to merge in, relative to the file ([splitting a large Gorunfile](gorunfile.md#splitting-a-large-gorunfile)), or `git::` repositories pinned with `?ref=` ([tasks from a git repository](gorunfile.md#tasks-from-a-git-repository)) |
| `log_level` | `debug`, `info`, `warn` or `error`; servers and tasks inherit it |
| `max_parallel` | servers at once; `0` (default) means all |
| `max_task_parallel` | tasks at once per host; `0` (default) means one at a time, `-1` means all |
| `envvars` | env vars for every task |
| `vars` | template variables for every server, read as `{{.Server.Vars.KEY}}` |
| `raw` | keep the global `vars` and `envvars` exactly as written (they are [templates](gorunfile.md#templates) otherwise) |
| `[ssh]` | only `config_file` (or `config`) is used: the SSH config every host reads (and it makes every host use SSH) |

**`[tasks.<name>]`**

| Key | Description |
|---|---|
| `cmd`, `cmd_file` | the command (pick one); a [template](gorunfile.md#templates), like every setting |
| `copy` (also `copies`, `upload`, `files`) | file copies: `src` (with `render = true` to fill the file in) or `content`; `dst` (or `dir` with `src`); `mode` (octal, e.g. `0644`); `owner` and `group`; `raw` |
| `depends_on` | tasks that must run first |
| `sudo` | run with `sudo -n` |
| `shell` | shell for local hosts (default `sh -c`) |
| `envvars` | env vars for this task (values are templates) |
| `vars` | [template variables](gorunfile.md#task-variables) for this task: a map, which may hold nested tables and lists |
| `log_level` | log level for this task |
| `timeout` | Go duration, default `30m` |
| `retries`, `retry_delay`, `retry_unsafe` | [retries](gorunfile.md#retries) |
| `raw` | no [templates](gorunfile.md#templates): the task's settings are used exactly as written |
| `check`, `check_copies`, `verify` | [checks](gorunfile.md#checks-run-only-when-needed): skip the task when there is nothing to do (a command, or an MD5 comparison of its copies), and confirm the change afterwards |
| `description`, `details`, `rerun` | [descriptions and rerun safety](gorunfile.md#descriptions-and-rerun-safety) |
| `local` | run only on local (no-SSH) servers; without it, the task runs only over SSH |
| `[tasks.<name>.debian]`, `.redhat`, `.alpine`, `.arch` | the task's `cmd`, `cmd_file`, `check`, `verify`, `shell`, `sudo`, `timeout`, `copy`, `envvars` and `vars` for servers of that family; gorun reads each server's `/etc/os-release` to choose ([servers with different distributions](gorunfile.md#servers-with-different-distributions)) |

**`[bundles.<name>]`**: `tasks` (task names and `@bundles`), `description`, `vars` (template variables for the tasks it pulls in), `watch` ([check regularly](gorunfile.md#know-when-a-server-has-changed) that servers still have it), `watch_cron` and `watch_timezone` (when; default every day at 07:00) and `raw` (keep its vars as written).

**`[server_groups.<name>]`**: `tags`, `tasks`, `envvars`, `vars`, `raw` (keep its vars and envvars as written), `log_level`, `distro` (its servers' distribution, instead of reading `/etc/os-release`) and an `ssh` table.

**`[[schedule]]`**: `name`, `target` (a task or `@bundle`), `cron` or `at`, `timezone` and `missed` (`skip` or `run`); [schedules](schedules.md).

**`[servers]`**: `tasks`, the list every host runs.

**`[servers.hosts.<name>]`**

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
| `distro` | its distribution (`ubuntu`, `rocky`, ...) or family, used instead of reading `/etc/os-release` for tasks with parts per distribution |
| `ssh` | `username`, `port`, `identityfile`, `password`, `config_file` |

## Keyboard shortcuts

The bottom line of every screen shows the keys you need most, and **?** the rest. The arrow keys, home/end,
pgup/pgdn and tab work everywhere, and so do the vim keys that do the same
([the full table](running.md#moving-around)).

| Screen | Keys |
|---|---|
| [Picker](running.md#the-picker) | space pick · enter run (asks first, d dry run) · a pick all · n none · A run all · tab tasks · → details · / search · 1–3 tabs · q quit |
| [Live view](running.md#watching-a-run) | ↑ / ↓ move · enter show / hide tasks · v every task · e / E, c / C open / close · / search · q stop (asks first) |
| [Lists](running.md#checking-a-gorunfile-before-you-run-it) (`gorun list`) | → / ← open / close · e / E, c / C open / close all · / search · q quit |
| [History](running.md#history) | enter open · tab details · / search · y copy command · d delete (asks first) · t keep the newest · esc back |
