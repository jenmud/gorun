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
gorun [options] <Gorunfile>
```

Flags take one or two dashes and can go before or after the Gorunfile, except `-version`,
`-dump` and `-complete`, which must come first.

| Flag | Description |
|---|---|
| `-run`, `-r` | run without the picker (needed when there is no terminal) |
| `-v` | verbose: list every task and its output |
| `-plain` | plain lines instead of the TUI, and the `-list-*` trees printed in full (the default when stdout isn't a terminal) |
| `-server <name>` | only this server; repeatable, globs allowed |
| `-exclude-server <name>` | not this server; repeatable, globs allowed |
| `-tag <tag>` | only servers with this tag; repeatable, all must match |
| `-group <group>` | only servers in this group; repeatable, all must match |
| `-task <name>` | only this task (with its dependencies); repeatable, globs and `@bundles` allowed |
| `-bundles <name>` | replace each selected server's task list with these bundle(s); repeatable, globs allowed |
| `-parallel <n>` | at most n servers at a time; `0` means all (overrides `max_parallel`) |
| `-force` | run every task even when its [check](gorunfile.md#checks-run-only-when-needed) says there is nothing to do |
| `-check` | a dry run: only run the [checks](gorunfile.md#checks-run-only-when-needed), and report which tasks would run |
| `-list` | list everything: servers, tasks, bundles, groups and tags, one section each (a collapsible tree in a terminal) |
| `-list-servers` | list servers with their groups, tags and task lists (a collapsible tree in a terminal) |
| `-list-tasks` | list tasks as a dependency tree (collapsible in a terminal) |
| `-list-tags` | list tags and their servers (a collapsible tree in a terminal) |
| `-list-groups` | list server groups and their servers (a collapsible tree in a terminal) |
| `-list-bundles` | list bundles and what they expand to (a collapsible tree in a terminal) |
| `-init [Gorunfile]` | write a new Gorunfile (default `Gorunfile`, never overwriting): in a terminal it asks for the servers and the login, logs in to each server to check it (showing the fix for any that fail), asks for starting tasks, and offers a dry run of what it wrote; tasks are written for every distribution so each server runs its own part; `-title`, `-hosts 'web1=10.0.0.5,db=10.0.0.6:2222'`, `-distro`, `-user`, `-key` and `-add` answer the questions |
| `-lint` | check the Gorunfile for mistakes and risks that loading it doesn't catch, and exit 1 when there is an error (see [linting](running.md#linting-and-the-doctor)) |
| `-doctor` | check the Gorunfile (its lint errors and warnings first), then each selected server over SSH, changing nothing: it connects, who it logs in as, its distribution, passwordless sudo, free disk and the clock; exit 1 when the Gorunfile has an error or a server fails |
| `-library` | list the built-in task catalog: ready-made tasks for Ubuntu and Debian, RHEL and its rebuilds, Alpine and Arch, with the values each asks for; with `-distro`, only that distribution's |
| `-add NAME[:param=value,...]` | save a catalog entry's tasks into the Gorunfile, such as `-add fail2ban:n=3`; repeatable |
| `-distro <name>` | write `-init` and `-add` tasks for one distribution only, and list only its `-library` entries: `ubuntu`, `debian`, `rhel`, `rocky`, `alma`, `fedora`, `alpine`, `arch`, or `any` for all; default: the family the Gorunfile's server tags name (as older `-init` files have), else every distribution, each task with a part per family (the releases the library supports are listed under [running gorun](running.md#starting-a-gorunfile-and-the-task-library)) |
| `-dump` | print a starting Gorunfile |
| `-dump-tasks DIR` | dump each task as a runnable shell file in DIR |
| `-update-includes` | look up every git include's ref again, update `Gorunfile.lock`, print the commits and exit |
| `-history` | browse past runs |
| `-h`, `-help-all` | `-h` shows the flags you need most; `-help-all` shows every flag and environment variable |
| `-why` | explain the newest failed run (of the Gorunfile, when one is given): what failed on which servers, the end of what it printed, a likely fix, what it held up, and the command that runs it again (see [why a run failed](running.md#why-a-run-failed)) |
| `-serve [Gorunfile]` | start the web service (scheduler, NATS, web UI) on a Gorunfile; without one it keeps the Gorunfile in the history database; `-web` is an alias |
| `-live` | with `-serve`: only the Live, History and Assistant pages, for runs started elsewhere; no Gorunfile, given or kept in the database |
| `-pull-model` | download the web UI assistant's llama.cpp and model now, into `GORUN_LLM_DIR`, instead of on its first question; prints where each is |
| `-complete <kind>` | print shell completion candidates |
| `-version` | print the version |

## Environment variables

They can also be set in a `.env` file in the current directory, which never overrides variables
already set.

| Variable | Default | Description |
|---|---|---|
| `GORUN_NAME` | `gorun` | name for OpenTelemetry and NATS |
| `GORUN_DB_PATH` | `~/.gorun/gorun.db` | history database: an SQLite file, or a `postgres://` or `mysql://` URL (see [storage](storage.md)) |
| `GORUN_CACHE_DIR` | `~/.cache/gorun` | where git includes are fetched and kept, and the folders `gorun -serve` writes an imported Gorunfile's files to |
| `GORUN_LOG_FILE` | `~/.gorun/gorun.log` | log file |
| `GORUN_ADDRESS` | `:8080` | web UI listen address |
| `GORUN_ADMIN_PASSWORD` | unset | web UI: a password that signs in as `admin`, who may change everything; users kept in the history database are added on the Users page instead (see [signing in](web.md#signing-in)) |
| `GORUN_PROXY_USERS` | unset | web UI: comma-separated users an auth proxy names who are plain users (may run tasks and edit), or `*` for anyone it names; admins go in `GORUN_ADMINS` |
| `GORUN_ASSISTANT_CAPTURE` | unset | web UI: keep every assistant answer in the history database for training, as the Training data page's **Turn on** does (see [training data](web.md#training-data)) |
| `GORUN_ADMINS` | unset | web UI: comma-separated users an auth proxy in front of gorun names in `X-Forwarded-User`, `X-Auth-Request-User` or `Remote-User`, who are admins |
| `GORUN_EVENT_TOPIC` | `gorun.events` | NATS topic for events |
| `GORUN_SKIP_NATS` | unset | set to skip NATS |
| `GORUN_LABELS` | unset | your own labels for every run, e.g. `ticket=CHG-42,team=ops` (see [who ran it](integrations.md#who-ran-it-and-where)) |
| `GORUN_NATS_CLIENT_URL` | `nats://127.0.0.1:4222` | NATS server; `gorun -serve` starts its own there when it is on this machine and not running |
| `GORUN_NATS_CLIENT_NAME` | `GORUN_NAME` | NATS client name |
| `GORUN_NATS_CLIENT_ALLOW_RECONNECT` | `true` | reconnect automatically |
| `GORUN_NATS_CLIENT_RECONNECT_WAIT` | NATS default | wait between reconnects, e.g. `2s` |
| `GORUN_NATS_CLIENT_TIMEOUT` | NATS default | connection timeout, e.g. `5s` |
| `GORUN_NATS_SERVER_CONFIG` | none | NATS server config file for the server `gorun -serve` starts when none is running; see [integrations](integrations.md#events-nats) |
| `GORUN_LLM_CPU` | unset | `1` runs the built-in model on the CPU only, never offloading to a GPU. Use it when the GPU is virtual or software (such as a VM's emulated GPU), which llama.cpp counts as a GPU but is slower than the CPU |
| `GORUN_LLM_DIR` | `$GORUN_CACHE_DIR/llm` | where the built-in model and llama.cpp are kept, and downloaded to on first use or by `-pull-model` |
| `GORUN_LLM_URL` | unset | an OpenAI-compatible API for the web UI's assistant and task generator to use instead of the built-in model, such as `http://localhost:11434/v1` for Ollama, llama.cpp's `llama-server`, LM Studio or a hosted one; `https://api.anthropic.com` uses Claude (see [Claude](web.md#claude)); a provider an admin picks on the Assistant page wins over these three |
| `GORUN_LLM_MODEL` | gorun's Qwen3 4B | built in: a GGUF file's path or `https://` URL; with `GORUN_LLM_URL`: the model's name there (default `qwen3:4b-instruct`, or `claude-opus-5-5` for Claude) |
| `GORUN_LLM_API_KEY` | unset | sent as a bearer token, for hosted APIs; for Claude, the Anthropic API key (else `ANTHROPIC_API_KEY`) |

The instrumented build also honours the standard `OTEL_*` variables (see
[Logs and OpenTelemetry](integrations.md#logs-and-opentelemetry)).

## Gorunfile keys

`gorun -dump` prints a Gorunfile that documents every one of these in place.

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

**`[bundles.<name>]`**: `tasks` (task names and `@bundles`), `description`, `vars` (template variables for the tasks it pulls in) and `raw` (keep its vars as written).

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

Press **?** (or **ctrl+k**) on any screen for the full list. Every screen takes vim keys and the
plain keys that do the same: j/k or ↑/↓, h/l or ←/→, gg/G or home/end, ctrl+u/ctrl+d or pgup/pgdn,
H/L or ctrl+w h/l or tab for panes, gt/gT or shift+tab for tabs, and **/** to filter
([the full table](running.md#moving-around)).

| Screen | Keys |
|---|---|
| [Picker](running.md#the-picker) | space select (Bundles: check bundle) · l / h details · L / H panes · / filter · enter run · alt+a run all · alt+d clear selection · gt / 1–5 tabs · q quit |
| [Live view](running.md#watching-a-run) | j / k move · enter, l / h show / hide tasks · / filter · v verbose · e / E, c / C expand / collapse · q quit |
| [Lists](running.md#checking-a-gorunfile-before-you-run-it) (`--list-*`) | enter, l / h open / close · gg / G · / filter · e / E, c / C expand / collapse · q quit |
| [History](running.md#history) | enter, l open · / filter · y copy command · d delete · t keep the N newest · esc back |
