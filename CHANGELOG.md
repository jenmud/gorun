# Changelog

Release notes for each tag are generated from the commit subjects (see `.goreleaser.yaml`), so
the subjects say what changed. This file lists the changes since the last tag, and is copied into
the release notes when a version is cut.

## Unreleased (since v0.78.0)

- A save that fails can't be missed: a message at the top of the window says why, and the editor goes to the
  line that is wrong and marks it, whether you saved with the button, Ctrl+S or `:wq`.
- Text pasted into an editor gets ordinary spaces in place of the invisible ones web pages add, which made a
  Gorunfile fail with *illegal character in key*.
- In a short window, the Gorunfile editor no longer covers its Save button.

## v0.78.0 (since v0.77.0)

- `gorun web` starts with a login: when nobody is an admin yet, it makes the user `admin`, prints a generated
  password where it starts (`docker logs` in Docker), and asks you to choose your own when you first sign in.
  Until you do, each start prints a new one. Nothing changes if you have an admin, `GORUN_ADMIN_PASSWORD` or an
  auth proxy. **A gorun with no login gets one when you upgrade**: look for the password in its output.
- Webhooks post to Microsoft Teams: pick **Microsoft Teams** on the Webhooks page and paste the address from
  Teams' **Workflows** app. Each run arrives as a card with what happened and a **View run** button.
  **Not tried in a real Teams channel yet**: press **Send a test** and look for the card in Teams.

## v0.77.0 (since v0.76.0)

- Choose when a watched bundle is checked: edit the bundle and give a cron pattern and a time zone, as for a
  schedule, or set `watch_cron` and `watch_timezone`. Without them it stays every day at 07:00. Live now says
  when the next check is.
- A schedule whose cron never comes, such as 30 February, no longer runs over and over.

## v0.76.0 (since v0.75.0)

- Know when a server has changed: add `watch = true` to a bundle, or turn on **Check every day that servers
  still have this** when you edit it. gorun does a dry run of it every day at 07:00 on the servers that list its
  tasks. It never changes a server. Live says how they are in one line, with a button to run what is needed.
- Your webhooks get a message only when a server newly needs a change, such as *web-2 needs 2 changes (Copy
  site files, Open the firewall)*. Tasks without a `check` can't be judged, so gorun says how many there are.
- `gorun doctor` warns about tasks with no `check` or no `verify`, and **Your servers** under Check now lists
  the Gorunfile's errors and warnings too. Each is one warning that names every such task, however many there
  are, and tasks without them still run. For a task that should run every time, write `check = "false"`.
  Before, these were suggestions, and missed tasks that use `cmd_file` or only copy files.
- Fix a failed step where it failed: on **Live** it shows what went wrong and the likely fix, and **Try again
  from here** runs that step and the ones after it that didn't finish, in the same list. What is done isn't
  repeated. A server that couldn't be reached has **Try again**.

## v0.75.0 (since v0.74.0)

- **Run** shows what will run before you press the button: a line for each server, with a dot per step and
  how long it usually takes. Click it for its tasks as numbered steps, in the order they run, with the ones
  another task needs first.
- **Live** shows the same lines, with the step each server is on and its time so far. Click one and each number
  turns into a green tick when its task finishes, or a red cross if it fails, with how long it took. A server
  that fails opens by itself. Steps stay in the order they ran; History still lists the slowest first.
- A dry run (**Check only**) shows on the steps: each says **Already done** or **Will change**, and each server
  how many will. **Run 4 changes** then does them, on just the servers that need it.
- A run started from the web UI is already open when Live appears.

## v0.74.0 (since v0.73.0)

- Save passwords, tokens and keys encrypted: `gorun secret set DB_PASSWORD`, or the new **Secrets** page
  under Set up. Use one in a task with `envvars = { DB_PASSWORD = "$DB_PASSWORD" }`, or as a server's SSH
  `password = "$NAME"`. Variables from gorun's environment and `.env` work as before.
- Back up `gorun-secret.key`, made beside the history database when gorun first needs it. In Docker it is on
  the `/var/lib/gorun` volume; `GORUN_SECRET_KEY_FILE` puts it elsewhere.
- A secret's value shows as `***` in output, logs, history, webhooks and events. So does any `envvars`
  value whose name sounds secret. Runs saved before this version keep what they printed.
- Webhook addresses and signing secrets, the assistant's API key and the key that signs you in are
  encrypted too. Ones saved before are encrypted the first time `gorun web` starts, and nobody is
  signed out. **With Postgres or MySQL, make a key first**: see
  [upgrading](docs/storage.md#the-key-for-saved-secrets). Database backups made before still hold the
  old values.
- `gorun secret reset` clears what can't be read when the key file is lost for good.
- Fix: a webhook that couldn't be delivered showed its whole address, which for Slack and Discord holds
  a token, on the Webhooks page and in the log.
- Fix: a user name or token in a git include's address is no longer kept in the history.
- `gorun doctor`, Lint and a failed task name a `$NAME` that is neither saved nor in the environment.
- `envvars` values may have several lines, such as a private key.
- **Add a task** on the Tasks page begins from a common job: install a package or a service, add a
  user, copy a file, make a folder. Type the name and the task appears, with its check, command and
  verify, to read and change before you add it. After that it is your task, and gorun never changes it.
- The same in a terminal: `gorun add package:nginx`, `service:`, `user:`, `folder:` and `file:`.
  `gorun add package` asks which package, and `gorun add` shows the task it wrote.
- Tasks from the library read better: written in the order you would, for your servers' distribution
  alone when gorun knows they all run the same one, and with what the distributions share written once.
- The starters are tested on Ubuntu, Debian, Rocky, Fedora, Alpine and Arch, each week and with every
  change to them.
- Fix: a task from the library is named after its package when you give no name. `gorun add
  package:pkg=nginx` used to write a task called `htop`. `package` and `service` now need their
  package: they no longer fall back to an example one.
- Fix: the library's check for a package on Ubuntu and Debian took one that was removed, with its
  settings left behind, for installed.

## v0.73.0 (since v0.72.0)

- On Live, open a run to see a progress bar for each server, and open a server to see one for each task.
  A running task's bar fills by how long the task usually takes.
- History and the live view say "(no output)" under a check, command or verify that printed nothing,
  instead of leaving its output out.
- In the website's playground the disk check prints its result, and a task whose check is `false`
  runs every time.

## v0.72.0 (since v0.71.0)

- History has a timeline: slide back and forward through the runs, and on to what is scheduled next.
  Rest the mouse on a run, or press **Time spent**, to see which task ran when on each server and which
  took the longest.
- gorun saves when each task started, and task events carry it as `started_at`.
- A **Map** page shows your servers by group, coloured by their last run and lit up while one is going.
  Tap a server for its runs, or to run something on it.
- The install script says how to put gorun on your `PATH` when it isn't there, with the line for your
  shell, so the first `gorun` after an install no longer ends in "command not found".

## v0.71.0 (since v0.70.0)

- SSH just works: with no key or user in the Gorunfile, gorun logs in as `ssh` does, with your SSH
  config, your own user name, ssh-agent and the usual keys in `~/.ssh`. A server whose `ssh` works
  needs only its address and user.
- A key with a passphrase works through ssh-agent, also as `identityfile`.
- A refused login says which user and keys gorun tried and what it skipped, and `gorun doctor`, the
  run's page and `gorun why` say what to do: `ssh-add`, `ssh-copy-id`, or set `username`.
- Get started and **Add a server** need only an address. Get started no longer fills in a user and
  key, which won over your SSH config.
- A server with a hostname but no `ssh` settings, which gorun takes for this machine, is pointed out.
- Doctor gives up in time on a server that accepts the connection and then says nothing.
- The Docker `latest` tag stays on the default image, not the `-llm` one.

## v0.70.0 (since v0.69.1)

- The library builds for WebAssembly, so a web page can load and check a Gorunfile in the browser.
- `go run ./cmd/wasm` builds the gorun command itself for a web page, with its picker, live view and
  history. There it acts out connections and commands. The website's playground uses it.
- The Gorunfile editor suggests more: server groups for `groups`, tags in use for `tags`, the keys of a
  login written as `ssh = { … }`, `ssh`, `vars` and `envvars` as keys, names on the next lines of a
  list, and whole new tasks, servers, bundles, groups and schedules when you type `new`. Names come up
  while the file has a mistake in it too, and a list doesn't offer what it already has.
- Pointing at a key in the Gorunfile editor explains it.
- Tab takes a suggestion, as Help says. Enter after a value typed in full starts a new line, and
  nothing is suggested inside a multi-line script.
- The docs show how to share one SSH login between servers with a group, step by step, and say which
  settings are required. The assistant answers from them.
- The **Add a server** form says the SSH user can be left empty when a group has the login.

## v0.69.1 (since v0.69.0)

- The list of unsaved tasks keeps its rounded corners.

## v0.69.0 (since v0.68.1)

- The web UI has a new look and feel after Apple's: system greys and blue, large titles, pill
  buttons, switches, and glass bars the page shows through.
- It moves: pages fade from one to the next while the marker behind the open one glides along,
  sections open and close smoothly, buttons spring back when pressed, and a new run rises into Live.
  A device set to reduce motion or transparency gets neither.
- On phones the page bar floats at the bottom, the menu is a sheet you can pull down to close, the
  page's title moves into the header as you scroll, and schedules are listed as cards.
- The web UI opens in the dark theme. **Look** in the menu still has light, and as your device is set.
- Deleting, replacing and stopping ask in gorun's own dialog, not the browser's.

## v0.68.1 (since v0.68.0)

- Live no longer throws confetti when a run you started passes.
- Settings and the editor's hints say `gorun web` where they still named the old `-serve` flag.

## v0.68.0 (since v0.67.0)

- The web UI has a new look, with icons, a light theme beside the dark one (it follows your device;
  **Look** in the menu picks one) and a bar of pages at the bottom on phones.
- **Run** asks **Where?**, **What?** and **How?**, and sums up what will happen beside **Run now**.
- **Live** says in words how things are going, with a ring that fills as tasks finish.
- The **Gorunfile** menu is now **Set up**, and Lint and Doctor under **Check** are **Your
  Gorunfile** and **Your servers**. Every page's address is the same.
- The assistant's page starts with the chat; its model and provider are under **Assistant settings**.
- **Needs attention** on Live starts open, as it was meant to.
- The terminal screens have a new look and simpler words: tabs you can see, one short line of the
  keys that matter, and a help page (**?**) that starts with the plain keys. The vim keys still work.
- **Enter in the picker asks before it runs.** It shows what will run and where, and offers a **dry
  run**. Plain letters replace the alt keys, which still work: **a** picks all, **n** none, **A** runs all, **v** shows every
  server's tasks, **e** / **c** show and hide details.
- The live view shows the whole run's progress and a line per server, and a failure's box gives the
  likely fix. **q** asks before it stops a run; ctrl+c still stops it at once.
- History lists the newest run first, opens a failed run on what went wrong, shows a task's output
  without another key, and asks before deleting a run.
- The picker's Tasks tab lists each task once and explains bundles, and clicks work there and in
  History.

## v0.67.0 (since v0.66.2)

- A server's add and edit forms on **Servers** pick its tasks. A run on a server with no tasks says
  so and links to its form, where it used to blame local servers; the Run page marks such servers,
  and `gorun run` names them too.
- A failed run's page shows the **Likely fix** `gorun why` gives, says when it was the verify that
  failed, and has **Run again on the failed servers**, which runs only what didn't finish there.
- An unknown key in a Gorunfile is reported with its line and the key you likely meant:
  `tasks.web.needs on line 5 (did you mean "depends_on"?)`.
- History's empty page links to Run, and the likely fixes name `gorun doctor`, not the old flag.
- Help shows picking a server's tasks and running a failed run again, with its clips recorded again.

## v0.66.2 (since v0.66.1)

- Each part of the Gorunfile has its own tab in the top row, which no longer repeats inside
  Servers and settings: **Get started** (now first), **Servers**, **Tasks**, **Bundles**,
  **Schedules**, **Library**, **Settings** and, for stored Gorunfiles, **All Gorunfiles**.
  **Servers** holds the servers and server groups; **Settings** (`/config/settings`) the
  Gorunfile's files, load, import, export and NATS.
- **Generate tasks** moves to the Tasks page. The tasks it writes wait there, shown as the TOML
  they will be saved as, with **Save** and **Discard**.
- Tasks, bundles and schedules have a **Remove** button on their own pages, saved at once like
  adding and editing them. Something still in use, such as a task a server or bundle lists, is
  put back, and the page says why.

## v0.66.1 (since v0.66.0)

- **Servers and settings** shows its parts as tabs instead of a side column: Servers, Server
  groups, Tasks, Bundles, Schedules, Gorunfile (import, export and the files) and NATS, each with
  its add form above its list and a count. Unsaved changes sit in a bar above the tabs with
  **Save** and **Discard**. Switching is instant, the address keeps the tab (`/config?tab=nats`),
  and a change made on a tab comes back to it.
- The header's run indicator reads "1 run running · 2/4 tasks" again on a wider screen. Since
  v0.66.0 it lost two spaces and read "1 runrunning · 2/4tasks".

## v0.66.0 (since v0.65.0)

### Get started

- A **Get started** wizard (**Gorunfile → Get started**, `/setup`) walks someone new through
  their first run in three steps: add a server (its address, name, SSH user, private key and
  **Distribution**, filled in with who gorun runs as and the first usual key found), check gorun
  reaches it over SSH (Doctor on that server, with how to fix what failed), and run a sample
  `hello-gorun` task that prints the server's hostname, system and uptime, with a link to the run.
  Each step saves straight to the open Gorunfile. Live offers it while the Gorunfile has no server
  reached over SSH. Running the sample needs a signed-in user, and the page's controls are
  disabled when signed out.
- Doctor reads the same resolved key paths a run does: a `~/` identityfile failed the check but
  worked in a run. A failing server shows in red.

### The web UI on a phone

- Every page fits a phone. Below 768px wide the header is one row (the logo, the live dot, the
  run indicator and a **Menu** button) and the pages, the time zone, signing in, Webhooks, Users
  and GitHub fold behind the button. The Gorunfile and Check tabs scroll sideways in one row and
  start at the page shown.
- History shows the status, run, time taken and failures on a phone, with the start time,
  servers and tasks under each run's title; Schedules scrolls sideways instead of squeezing its
  columns. Live run cards and Users rows no longer crush their names into a narrow column.
- On Stats a tap on a chart shows its numbers, and a tap elsewhere or a scroll hides them.
- Form fields use 16px text on a touch screen, so a phone no longer zooms in when one is tapped.
  Wider screens look as before.
- The header and the Gorunfile and Check tabs stay at the top of the screen while a page scrolls,
  on a phone too; a link to part of a page lands below them, and an open phone menu taller than
  the screen scrolls inside itself.

### Servers whose distribution gorun doesn't know

- Before the assistant writes tasks, in chat or with **Generate tasks** on the Config page, gorun
  reads `/etc/os-release` on each server it can't place yet (no `distro`, no family tag, nothing
  read by a run or Doctor): up to 16 at once, 8 seconds in all, and a server that can't be read
  waits 10 minutes before it is tried again. Chat shows "Reading which distribution … runs" meanwhile.
- What Doctor, the setup wizard's check or that read finds is kept in the history database (the
  `server_distros` setting), so it outlasts a restart. It is dropped once the server's address changes.
- The assistant is told by name which servers gorun still can't place, and the reply says so under
  the tasks: they assume Ubuntu or Debian there, with how to set it. Generate tasks says it too.
- Adding a server, on the Config page or in the **Get started** wizard, asks for its
  **Distribution** (or *Detect it*), and the server's Edit form has it too. After the wizard's
  SSH check, it shows the distribution it read with **Keep it in the Gorunfile**, or a list to
  pick from when it couldn't read it.
- The model was trained without the new sentence about unknown servers; it agrees with the old
  default, so no retraining is needed, but the next model's data includes it.

## v0.65.0 (since v0.64.0)

### Webhooks

- A new **Webhooks** page (`/webhooks`, in the header). **Add a token** and a git push, a CI
  pipeline or an alert can start a run with `POST /hooks/<token>`, without signing in. Each token
  is limited to the servers, and stored Gorunfiles, it may run, and can be tied to tasks, a bundle
  or a schedule; a call can also pick them in a JSON body or the query string (`tasks`, `bundle`,
  `schedule`, `servers`, `gorunfile`, `check`, `force`). Only the token's SHA-256 hash is kept,
  and it is shown once. Making one needs a signed-in user. Every call is listed with its status
  and run, and the run shows in History and Stats as started by `webhook`.
- **Add a webhook** and gorun posts to Slack, Discord or any URL when a run starts, fails,
  finishes or changes something, with a run summary, the failed tasks and a link to the run.
  With a secret, the body is signed in `X-Gorun-Signature-256` (HMAC-SHA256, as GitHub signs).
  Failed posts are tried again, the page shows the last answer, and **Send a test** checks a URL.
- `GORUN_PUBLIC_URL` sets the address the run links point at.
- The history database gains the `hook_tokens`, `hook_calls` and `webhooks` tables (migration 9).

## v0.64.0 (since v0.63.0)

### The assistant's model is v10

- The default model is now `gorun-qwen3-4b-v10-q4_k_m.gguf`: v8 trained on the per-distribution
  seeds (Rocky and mixed fleets), the task catalog as worked examples, and commands with double
  quotes written in `'...'` or `'''...'''`. On the same 120 held-out questions it scores 103,
  against 101 for v9 (not published) and 99 for v8: tasks written in chat 20 of 20 (v8 16), and
  both mixed-fleet edits. It still sometimes writes `\$` inside `"..."` or nests `'...'`, which
  doesn't load and goes back to the model to fix. Pin v8 with `GORUN_LLM_MODEL` if you need it.
- The assistant builds on the task catalog: a request a catalog entry does shows that tested
  entry, for the servers' distribution and with the request's values, as a worked example.
- The assistant's prompt says a command with a double quote or a backslash goes in `'...'` or
  `'''...'''`, which TOML takes as written.

### Web UI

- Every date and time shows in the browser's time zone, or the one picked in **Times in** in the
  header, on every page: History, run pages, Schedules, Stats (labels, tooltips, day buckets and
  the heatmap), saved Gorunfiles and their versions, task and bundle history, Users and Training
  data. The browser keeps the pick and open tabs follow it; hover a time for seconds and the zone.
  The Schedules page's own zone picker is gone, and a new schedule starts in the picked zone.
- Fix: the Stats page said "could not load" when runs in the range had no failures.

## v0.63.0 (since v0.62.0)

- A new **Stats** page (`/stats`) charts the history like a Grafana dashboard: a time range (1h
  to 90d, or all) with drag to zoom, filters by server, task, who, how runs start and run title,
  auto refresh, tiles that compare with the period before, runs, run duration, success rate and
  task outcomes over time with a shared crosshair and legend toggles, who runs it, how runs start,
  a weekday by hour heatmap, sortable server and task tables with trends, recent failures, the
  slowest runs, runs by title and by schedule. Its data is JSON at `GET /stats/data`.
- The Live page is about what is running now: a strip of live numbers, **Needs attention** with
  every failure on the page, running runs apart from finished ones, each running run's elapsed
  time with how long it usually takes and about how long is left, tasks marked **slow** when they
  take twice their usual time, a split progress bar (done, failed, skipped, running), and a filter
  with **Failures only**. Its stats moved to the Stats page.
- Signed out, every page is view only: buttons, forms and fields that would change something are
  disabled with a tooltip saying why, on every page and tab and in live updates, and the header
  says **view only**. Admin actions are disabled the same way for users who aren't admins.
- The assistant knows which distribution each server runs: its `distro`, what the newest runs
  read from it, what Doctor read, or a family tag from `gorun init`. It writes that family's
  commands (dnf on Rocky servers, not apt-get), and a `[tasks.<name>.<family>]` part per family
  when the servers run several. A reply whose task uses a package manager none of the servers
  has, or a part using another family's tools, is sent back to the model to fix. The library
  has `ServerDistro`, `DescribeOS`, `DistroNote` and `CheckDistros`, and `GenerateTasks` uses
  them. The training seeds gain Rocky and mixed-fleet scenarios with per-family answers, which
  reach the built-in model once it is trained again.
- Tasks the assistant writes are tested before they are offered: every `cmd`, `check` and
  `verify` must parse with `sh -n` (and `bash -n` for one run in the login shell), and one that
  doesn't goes back to the model to fix. Pick a server in **Try their checks on**, under the chat
  and on **Generate tasks**, and gorun runs only the new tasks' `check` commands there, as
  `gorun check` does, so nothing changes; a check that exits 126 or 127, or with a syntax error, is
  sent back to the model too, and one still broken after that is offered marked in amber. Trying
  needs a signed-in user. How the checks went is kept with saved chats and exported for training.
- The Help page has clips of the Live and Stats pages, and its assistant part says how it picks
  each server's distribution and tries the new tasks' checks. Its screenshots are recorded again.
  Video 5 covers the new Live page, the Stats page and view-only pages, and video 10 the
  assistant's distribution-aware tasks and Try their checks on.

## v0.62.0 (since v0.61.0)

- A run you know has stopped but still shows as running can be marked stopped straight away:
  **Mark stopped** on the History page, or **Mark as stopped** on the run's page. It is saved as
  failed and shows as "stopped · stale" with who marked it, when, and when it last reported, and
  the assistant is told it stopped reporting and was marked by hand rather than failing on its
  own. It can then be deleted. If the run finishes after all, its real result replaces the mark.
  History keeps the mark in new `marked_stopped_at` and `marked_stopped_by` columns
  (`history.Run` has `MarkedStoppedAt` and `MarkedStoppedBy`; `Store.MarkRunStopped`).

## v0.61.0 (since v0.60.0)

- The assistant no longer stops with "the prompt is N tokens, too long for the model's 8192": the
  built-in model holds 16384 tokens by default, and `GORUN_LLM_CONTEXT` sets it.
- A long chat with the assistant compacts as it goes: past eight messages, all but the newest
  question and answer become notes, each question as asked and each answer shortened, and the
  model reads them with the question. A chat still too long for the model notes more down and
  asks again. The notes are made without the model, so they cost nothing; a single question that
  doesn't fit says to raise `GORUN_LLM_CONTEXT`.
- A run whose program stopped without finishing it, such as a container that restarted itself
  mid-run, no longer shows as running forever and can be deleted: a run that hasn't finished or
  sent an event for an hour shows as "stopped reporting" on the History page, and Delete selected
  and Trim history remove it. History notes when each run last sent an event (a new
  `last_event_at` column; `history.Run` has `LastEventAt` and `Quiet`).
- The `llm` Docker image runs the assistant's model on an NVIDIA GPU: it has the Vulkan loader and
  the libraries NVIDIA's driver needs, points Vulkan at the driver's EGL library (which works
  without an X display), and asks the container toolkit for the driver's graphics part. Give the
  container the GPU (`--gpus all`, or a Compose device reservation) and nothing else. Without a
  GPU it runs on the CPU as before. The build context leaves out `training/` and other local
  build folders, which had made `docker build` copy tens of GB.
- The assistant's stats no longer say "GPU" when llama.cpp supports offloading but found no GPU
  device (as with the Vulkan loader installed and no driver): the model runs on the CPU and says
  why.
- The `gorun` CLI's environment help lists `GORUN_LLM_CPU` and `GORUN_LLM_CONTEXT`.

## v0.60.0 (since v0.59.0)

### Commands instead of flags
gorun has subcommands, and finds the Gorunfile itself: `./Gorunfile`, or the nearest one in a
parent folder, the way `make` finds a Makefile; `-f PATH` names another.

```
gorun                     the picker            gorun doctor   the Gorunfile, then the servers
gorun init                write a Gorunfile     gorun why      why the last run failed
gorun run [TASK...]       run, no picker        gorun history  past runs
gorun check [TASK...]     dry run               gorun web      the web UI
gorun list [KIND]         what's in it          gorun add      the task library
```

- Tasks and bundles are arguments: `gorun run deploy`, `gorun run baseline -s 'web-*'`. A name
  that doesn't exist is never guessed: gorun stops with `did you mean deploy?`. Unknown commands,
  servers and list kinds get the same hint, and `gorun deploy` points to `gorun run deploy`.
- Servers are chosen with `-s/--server`, `-g/--group`, `-t/--tag` and `-x/--exclude`.
- Exit codes: 0 ok, 1 a task failed (or `doctor` found a problem), 2 a command-line mistake.
- `gorun help COMMAND` shows one command's options; `gorun help --all` everything.
- `gorun completion bash|zsh|fish` prints a completion script for commands, options and the
  Gorunfile's names.
- A bare `gorun` with no Gorunfile offers to write one.
- `gorun doctor` reports a task and a bundle with the same name, since `gorun run NAME` couldn't
  tell them apart.
- The Docker image's entrypoint runs `gorun web` (`GORUN_FILE` still names the Gorunfile).

**The old flags are gone.** Each one stops with a pointer to what replaced it:

| Before | Now |
|---|---|
| `gorun Gorunfile` | `gorun` |
| `gorun Gorunfile -r` | `gorun run` |
| `gorun Gorunfile -r -task X`, `-bundles B` | `gorun run X`, `gorun run B` |
| `-server`, `-exclude-server`, `-tag`, `-group` | `-s`, `-x`, `-t`, `-g` (long forms `--server`, `--exclude`, `--tag`, `--group`) |
| `gorun Gorunfile -r -check` | `gorun check` |
| `gorun other/Gorunfile -r` | `gorun run -f other/Gorunfile` |
| `-list`, `-list-servers` (and the other `-list-*`) | `gorun list`, `gorun list servers` |
| `-lint` | `gorun doctor --no-ssh` |
| `-doctor`, `-why`, `-history`, `-init` | `gorun doctor`, `gorun why`, `gorun history`, `gorun init` |
| `-serve`, `-web`; `-serve -live` | `gorun web`; `gorun web --live` |
| `-library`, `-add NAME` | `gorun add`, `gorun add NAME` |
| `-dump` | `gorun init --example` |
| `-dump-tasks DIR`, `-update-includes`, `-pull-model` | `gorun dump-tasks DIR`, `gorun update-includes`, `gorun pull-model` |
| `-version`, `-help-all`, `-complete KIND` | `gorun version`, `gorun help --all`, `gorun completion SHELL` |

`gorun web` started in a folder with a Gorunfile now serves that file; started anywhere else, it
keeps Gorunfiles in the history database as before.

## v0.59.0 (since v0.58.0)

### The new menu, everywhere
- Messages, the starter Gorunfile and the docs name the new places: Gorunfile → Servers and
  settings (was the Config page), All Gorunfiles, Library, and Check for lint and doctor.
- `gorun -init` without a terminal suggests `-doctor` alone, since it checks the Gorunfile too.
- The Help page's screenshots and clips, the README screenshots and videos 1, 2, 4, 5, 7, 8, 10
  and 11 show the new menu and the three picker tabs. Video 7 shows how gorun reaches NATS in the
  NATS panel under Servers and settings, since the header now shows only a dot.

## v0.58.0 (since v0.57.0)

### Fewer places to look
- The web UI's menu is down to Live, Run, History, Gorunfile, Check, Assistant and Help.
  **Gorunfile** has tabs for its servers and settings, tasks, bundles, schedules, the library and
  (stored ones) every Gorunfile; **Check** has the Gorunfile (lint) and the servers (doctor).
  Users moved to the right, and the NATS status is a small dot.
- The picker has three tabs, Servers, Tasks and History: the bundles are at the top of Tasks,
  checked with space as before, and the Groups tab is gone (`gorun -list` and `-list-groups`
  show groups). The keys are 1 – 3 and ctrl+s / t / h; ctrl+b also opens Tasks.
- `gorun -h` shows the flags you need most; `-help-all` shows them all.
- `gorun Gorunfile -list` shows servers, tasks, bundles, groups and tags in one tree.
- `gorun Gorunfile -doctor` shows the Gorunfile's lint errors and warnings first, and fails on
  a lint error as well as on a server.

## v0.57.0 (since v0.56.0)

### A first run that checks as it goes
- `gorun -init` logs in to each server once it has the servers and the login, and shows what each
  runs, or what failed and how to fix it. Check again once fixed, change the servers, or go on.
  When every server runs one distribution family, it offers and writes only that family's tasks.
- After writing the Gorunfile it offers a dry run (`-check`), and says how to run it, open it in
  the browser, and find out why a run failed.

### Why a run failed
- `gorun Gorunfile -why` explains the newest failed run: each failed task with the servers it
  failed on, its command, the last lines it printed, a likely fix for common errors (a missing
  program or `sudo`, the package manager's lock, a full disk, DNS, an SSH login), what it held up,
  and the command that runs it again on those servers. A failed run ends by pointing to it.
- The library returns `gorun.ErrTasksFailed` when a run's tasks failed, for `errors.Is`.

### Fixes
- `gorun -init some/folder/Gorunfile` makes the folder, instead of failing after every question.

## v0.56.0 (since v0.55.0)

### One history database
- The CLI no longer uses a `gorun.db` in the folder it runs from. Like the web UI, it uses
  `GORUN_DB_PATH` when set, otherwise `~/.gorun/gorun.db`, so runs, Gorunfiles and schedules never
  split across two databases. To keep using a project's `gorun.db`, set `GORUN_DB_PATH=gorun.db`.

## v0.55.0 (since v0.54.0)

### History: delete chosen runs, trim to any number
- The History page has a tick box on each run and **Delete selected**, which asks first. Trim
  takes how many of the newest runs to keep (default 10) and says how many it will delete. A run
  still going is never deleted.

### Fixes
- Vim's `:w`, `:wq` and `:q` work again in every editor, Edit as text included: v0.54 hid vim's
  command line when the text lost focus, and typing `:` moves the focus into it.

## v0.54.0 (since v0.53.0)

### The editor knows the Gorunfile
- In Raw and in the Gorunfile's editor, completion lists the keys of the table the cursor is in,
  with what each does, the values a key takes after `=` (booleans, log levels, rerun, missed,
  distributions, and the tasks and bundles for `depends_on`, `tasks` and `target`), and the
  tables after `[`, with the task's own parts per distribution.
- Template completion writes a whole `if`, `range` or `with` block when one is picked, end and
  all; it completes after `(index .vars.list 0).`, and knows `.OS`.
- The Help page has **Every Gorunfile option**: every table and key, with what each takes and
  does. A test keeps it in step with gorun's types.

### Doctor checks distro
- `-doctor` and the Doctor page warn when a server's `distro` names another distribution family
  than its `/etc/os-release`: a run goes by `distro`, so it would run the wrong part there.
- The Help page covers the new task form, Depends on chips, parts per distribution, Lint's
  reasons and lines, Slowest tasks and the assistant's v8 behaviour.

## v0.53.0 (since v0.52.0)

### A facts task in the library
- `facts` reports each server's name, distribution and release, kernel, CPU architecture and
  count, memory, root disk, uptime and addresses. It changes nothing, works on every distribution
  (BusyBox included) and reports every run. `gorun Gorunfile -add facts`, or the Library page.

## v0.52.0 (since v0.51.1)

### A cleaner task form
- Adding or editing a task, on the Tasks page and on Config, is one simpler form: the description
  and command first, check and verify side by side, then the options (sudo, local servers only,
  depends on, timeout, retries) together. **Files to copy** and **Variables** fold away, and open
  when the task has some. Each field has a short hint instead of a paragraph.
- Lint's warning about a download piped into a shell says why: each run executes whatever the URL
  serves then, unchecked, and it says to download, check the sha256sum, then run it.
- Editing a task shows its parts per distribution (`[tasks.<name>.debian]`, `.redhat`, `.alpine`,
  `.arch`) in a **Per distribution** section, each with its command, check and verify, and saves
  them; a family with no part and no command of the task's own is marked as failing there.
- **Depends on** is picked from a dropdown of the other tasks: each pick becomes a chip and
  leaves the list, and its × puts it back.
- The editor's keys and line numbers are set once, in a bar beside **Save**, instead of above
  every editor, and vim's mode line and cursor show only in the editor being typed in.

## v0.51.1 (since v0.51.0)

### Slowest tasks open their card
- Clicking a task in the Live page's **Slowest tasks** opens the Tasks page with that task
  expanded, highlighted and focused. A task from a run of another Gorunfile, which the open one
  doesn't have, is marked **not in this Gorunfile** instead of linking to a card that isn't there.

## v0.51.0 (since v0.50.0)

### Lint shows the line it is about
- A lint finding about a command (needs sudo, no `-y`, a download piped into a shell, another
  distribution's tools) shows the line that set it off: under the finding on the Lint page, and
  after `>` in `gorun -lint`. Library: `Finding.Line`.

## v0.50.0 (since v0.49.0)

### One task for servers on different distributions
- A task can have a part per distribution family: `[tasks.<name>.debian]`, `.redhat`, `.alpine`
  and `.arch`, each with its own `cmd`, `cmd_file`, `check`, `verify`, `shell`, `sudo`, `timeout`,
  `copy`, `envvars` and `vars`. gorun reads each server's `/etc/os-release` once, after
  connecting, and runs the part for its distribution (matching `ID_LIKE` for derivatives), so a
  mixed fleet needs one task and one bundle instead of one per distribution. A family without a
  part runs the task's own `cmd`; with none, that server fails before any task starts and says
  which part to add.
- Templates see the distribution as `{{.OS.ID}}`, `{{.OS.Version}}`, `{{.OS.Family}}` and
  `{{.OS.Name}}`.
- `distro` on a server or server group names its distribution instead of reading `/etc/os-release`.
- `gorun -init`, `-add` and the web UI's Library and guided form write each catalog entry as one
  task with every distribution's part, and no longer ask for the distribution; `-distro` (or the
  page's picker) still writes one distribution's commands only.
- Lint checks each part, warns when a part uses another family's tools, and when a server with a
  family tag or `distro` runs a task with no part for it. Doctor fails a server that a task has no
  part for. Task events, the live view, `-plain`, the dashboard and the history show the
  distribution each task ran on and which part ran.
- Gorunfiles without parts or `.OS` run as before: gorun reads nothing extra from their servers.
  `[tasks.<name>.ubuntu]` and the like are refused with the family table to write instead.

### Init, lint, doctor and a task library
- `gorun -init` writes a new Gorunfile: it asks for the servers, their distribution, the SSH login
  and starting tasks, or takes them as flags. The web UI's Gorunfiles page has the same as a guided form.
- `gorun -lint` finds mistakes and risks that loading a Gorunfile doesn't: `apt-get` or `dnf`
  without `-y`, `pacman -S` without `--noconfirm`, secrets written into the file, an unreadable or world-readable key, commands that need
  sudo, tasks nothing uses, and tasks with no check or verify. It exits 1 on an error. The web UI
  has the Lint page.
- `gorun -doctor` checks each selected server over SSH, changing nothing: the login, the user, the
  distribution, passwordless sudo, free disk, the clock and systemd, with what to try for each
  problem. It exits 1 when a server fails. The web UI has the Doctor page.
- A built-in task library (packages and services, Docker, fail2ban, a firewall port, automatic
  updates, chrony, the time zone, a disk alert) written for Ubuntu and Debian, RHEL, Rocky, Alma
  and Fedora, Alpine (apk and OpenRC) and Arch, under the same task names. `-library` lists it,
  `-add` saves an entry's tasks into a Gorunfile, and `-distro` picks the distribution; the web
  UI's Library page does the same, and the guided form asks for it.
- Doctor names each server's distribution family, and gives Alpine's sudo and OpenRC their due. It
  warns on a distribution the library has no tasks for, and on a release older than it supports.
- Lint warns when a server tagged with one distribution family runs a task that uses another
  family's tools.
- The supported releases (Ubuntu 22.04+, Debian 12+, RHEL and its rebuilds 8+, CentOS Stream 9+,
  Fedora 40+, Alpine 3.18+, Arch) are listed on the Library, Doctor and New Gorunfile pages, in
  the Help page and in the docs.
- The Help page has steps for the guided form, the Library, Doctor and Lint, and the terminal
  commands in its cheat sheet.
- Library: `Config.Lint`, `Config.Doctor`, `Catalog`, `CatalogFor`, `DistroFamily`,
  `Config.AddCatalog` and `InitSpec`.

### The assistant's model is v8
- The assistant is set up as a Linux systems administrator: it answers only from what it is sent
  and says when that doesn't show something, asks first when a request to write tasks leaves out
  what it needs (the servers, the distribution), and declines questions that aren't about gorun,
  Linux, servers or deployment. Questions about a run send each task's whole record: its check,
  verify and command with their exit codes, and the end of stdout and stderr.
- The default model is now `gorun-qwen3-4b-v8-q4_k_m.gguf`: v6 trained with that context and the
  new scope seeds (v7), then on many more schedule timings, with replies that work out each cron
  field from the request before writing the cron. On a held-out set of 938 examples it scores
  87.2%, against v7's 83.5%: schedules are 118 of 118 (v7 put a cron's numbers in the wrong
  fields), writing tasks in chat 126 of 141, and summarising runs 149 of 149. Pin v6 with
  `GORUN_LLM_MODEL` if you need it.

## v0.49.0 (since v0.48.0)

### Run the built-in model on the CPU
- A virtual machine's emulated GPU counts as a GPU, so the built-in model was slow there. An admin
  can turn on **Run on the CPU only** on the Assistant page: the model never uses a GPU, from the
  next answer, and the choice is kept across restarts. `GORUN_LLM_CPU=1` does the same from the
  environment and can't be switched off on the page.

## v0.48.0 (since v0.47.0)

### Pick the assistant's provider on the page
- An admin can change who answers the assistant on the Assistant page's **Provider** panel,
  without restarting gorun: the built-in model, Claude with an Anthropic API key, or OpenAI or
  another OpenAI-compatible API such as Ollama or LM Studio. **Save and switch** takes effect at
  once; a chat already going finishes with its model, and the built-in model is closed to free
  its memory.
- The choice and its key are kept in the history database, so they last across restarts, and win
  over `GORUN_LLM_URL`, `GORUN_LLM_MODEL` and `GORUN_LLM_API_KEY`. **Use gorun's environment
  settings** forgets them. The key is never shown on the page again.
- Training: `train.py` and `export.py` take `--base` to train and export on another base model.

## v0.47.0 (since v0.46.1)

### Each task's and bundle's history, a running indicator, and no CDN
- While runs are going, every page's header shows how many and their tasks done, with a bar that
  moves while they work; it links to Live. On Live, a running run's progress bar moves and its
  running tasks pulse, so a long task still shows work being done.
- Editing a task or a bundle shows its history: each saved version of its Gorunfile that changed
  it, newest first, marked added, changed or removed, with the diff of that item alone.
  **Restore this version** puts it back as it was, saved as a new version so it can be undone.
- The web UI loads nothing from a CDN: its stylesheet (built from the templates with Tailwind),
  Datastar and the Inter font are built into gorun, so it works with no internet and pages make
  no requests to other hosts.

## v0.46.1 (since v0.46.0)

### Embedded NATS starts with a .env, and setting up a login is shown
- `gorun -serve` didn't start its NATS server when `GORUN_NATS_CLIENT_URL` was set, even to this
  machine's default address with nothing running there, as a `.env` file can leave it, so NATS,
  live updates and runs were off. A client URL on this machine with nothing answering now gets the
  embedded server at that address; one on another machine that doesn't answer is reported.
- `GORUN_NATS_SERVER_CONFIG` expands a leading `~/`, and a file that doesn't exist is a warning:
  the server starts with the defaults instead of not at all.
- With no login set up, the sign in page says how to set one up (add the first user, who is an
  admin, or set `GORUN_ADMIN_PASSWORD`) instead of sending you away, and the header links to it.
- The Config page's "saved versions" count links to the Gorunfile's versions.

## v0.46.0 (since v0.45.0)

### Import a checked-out folder, and versions of a Gorunfile
- The Config page imports a checked-out folder: pick the folder, then the Gorunfile in it. Its
  tasks, includes, scripts and files all come in; git's files and `.env` files are never sent.
  Without a pick, the Gorunfile nearest the top of the folder is used.
- A stored Gorunfile's versions are on the Gorunfiles page under **Versions**: each save, with the
  lines it added and removed, a diff against the version before or against the current one, and
  **Make current** to switch to any older version. The switch is saved as the newest version, so
  nothing is lost. Only the Gorunfile's text is versioned, not its files.

## v0.45.0 (since v0.44.0)

### Importing a repository keeps its scripts and files
- Importing a zip on the Config page, such as a repository from GitHub's **Download ZIP**, now
  keeps its other files with the stored Gorunfile: `cmd_file` scripts, and the config files its
  commands install or compare. Before, only the Gorunfile and its includes were kept, so every
  task with a `cmd_file` failed and commands reading files beside it found nothing.
- Each gorun on the database writes them to `stored/<name>/` in `GORUN_CACHE_DIR`, and that
  Gorunfile's tasks run their local commands, checks and verifies there, as beside a Gorunfile on
  disk. `.env` files and `.git/` are never kept. A new migration adds the `gorunfile_files` table.
- Export puts them back in the zip, so an import exports as it came in.
- Library: `Config.StoredDir` gives a stored Gorunfile a folder, and `Task.WorkDir` is the folder
  a task's local commands run in.

## v0.44.0 (since v0.43.2)

### Claude as the assistant
- With `GORUN_LLM_URL=https://api.anthropic.com` and an Anthropic API key in `GORUN_LLM_API_KEY`
  (or `ANTHROPIC_API_KEY`), the web UI's assistant and Generate tasks ask Claude, through
  Anthropic's Messages API and Go SDK. `GORUN_LLM_MODEL` picks the model, `claude-opus-5-5` by
  default. Replies stream in, the prompt and Gorunfile are cached between turns, and a declined
  question falls back to the model Anthropic picks. The page says the chat isn't private, as for
  any model server off this machine.
- The Help page's "Ask the assistant" step and the `gorun -serve` cheat sheet say how to use
  Claude or a model server.

## v0.43.2 (since v0.43.1)

### The image with the model is published
- Each release now also publishes the web service image with the assistant's model built in, for
  `linux/amd64` and `linux/arm64`: `ghcr.io/jenmud/gorun:X.Y.Z-llm`, `X.Y-llm` and `llm`
  (Debian, about 3 GB). The default Alpine image, `X.Y.Z`, `X.Y` and `latest`, can only use a
  model server through `GORUN_LLM_URL`.

## v0.43.1 (since v0.43.0)

### The assistant's model is v6
- The default model is now `gorun-qwen3-4b-v6-q4_k_m.gguf`, v5 trained one more epoch on the
  Docker, Docker Compose, Linux, output-parsing and template seeds, the corrections from real
  conversations, and schedules whose cron is spelled out field by field. On a new held-out set of
  821 examples it scores 83.2%, against v5's 82.3%: writing schedules is up from 53 to 58 of 68,
  diagnosing failed runs is 83 of 83, and whole-Gorunfile questions 92 of 93. Writing new tasks
  slipped a little (119 of 133, from 123), mostly TOML that doesn't load; every reply is still
  checked to load before it can be saved. Pin v5 with `GORUN_LLM_MODEL` if you need it.

## v0.43.0 (since v0.42.0)

### Help in the web UI
- A **Help** page, in the menu: a tutorial of the web UI in 13 steps, from opening a Gorunfile
  to scheduling a task, with screenshots and short animated clips of each step. Click one to
  enlarge it.
- Cheat sheets to come back to: templates, task settings, servers, groups and bundles, files to
  copy, cron, starting `gorun -serve` and secrets, and the editor's keys, normal and vim.
- A search box filters the steps, the sheets and their lines by every word typed (`/` focuses it).
- Each page's heading, each edit form's Form/Raw switch and each editor's bar has a **?** that
  opens its part of the Help page.
- The images are built into gorun (about 0.8 MB, WebP). `docs/screenshots/help.sh` records them
  again from a real `gorun -serve`.

## v0.42.0 (since v0.41.0)

### A code editor in the web UI
- The command, check, verify, files to copy, vars and env vars fields are code editors, with
  colours for shell, TOML and Go templates, and line numbers you can hide.
- **Keys**: normal, or vim, where `:w` saves the form and `:q` cancels it. Ctrl+S saves too.
- Vars, env vars and raw TOML can be edited as TOML, YAML or JSON, and are saved as TOML.
- Template completion: `{{` lists the actions, functions, the server's fields, `.vars` and the
  variables in scope, and after a `.` the keys under it, from the task's vars as typed. It knows
  what `.` and `$b` are inside `range`, `with` and `$x :=`. Typing the `}}` of an `if`, `range`,
  `with`, `define` or `block` adds its `{{ end }}`.
- The editor's choices are kept in the browser. It is built into gorun: no CDN, works offline.

### Raw mode and Edit as text
- Every edit form (tasks, bundles, schedules, servers and groups) has **Form** and **Raw**: Raw
  edits the item's own TOML, every setting included, the ones the form has no field for too.
- **Edit as text** on the Config page opens the whole Gorunfile, or any of its local or stored
  includes, in the editor. Saving checks it still loads first; a file that wouldn't is left as
  it was.

### Whole conversations kept for training
- With capture on, each answer keeps the whole conversation up to it, not only the newest turns
  the model is sent, and which conversation it belongs to.
- **Export JSONL** gives each conversation as one line: every question and reply, with each
  reply's rating and outcome in `meta.turns`. `?turns=1` gives a line a reply, as before.
- A new database migration adds the conversation to the kept answers, on SQLite, Postgres and
  MySQL.

### Training data
- Schedule replies spell out their cron field by field, and there are more timings and schedule
  examples, after v6's first build wrote `9 * 1 * *` for Mondays at 9am.

## v0.41.0 (since v0.40.4)

### Vars and env vars in the web UI's task forms
- The add and edit task forms, on the Tasks and Config pages, have **Vars** and **Env vars**
  fields: TOML, one `name = value` per line. Vars can be numbers, strings, lists or `[table]`
  sections; env vars must be strings, and a secret stays a `"${NAME}"` reference.
- Tasks the assistant writes may now nest tables and lists of tables in `vars`, as a Gorunfile
  can. They were refused as an unknown key.

### Training data for the next model
- New seeds for Docker (networks, volumes, pruning, health waits, log errors), Docker Compose
  (pull and up, unhealthy services, a compose file from a template), Linux (disk and failed-unit
  alerts, journald size, fstab mounts, open file limits), parsing command output with awk, grep
  and jq, and Go templates (vars, loops, `raw` for docker's own `{{ }}`, `<no value>`).
- Corrections from real conversations: the jq report over nested bet results, a verify that
  repeats a broken command, Windows line breaks, a missing sudo, sudo for the gorun user, and
  tools in gorun's Docker image.

## v0.40.4 (since v0.40.3)

### Commands entered in the web UI run in sh
- A command, check or verify of more than one line, entered or edited in the web UI's task
  forms, was saved with the browser's \r\n line breaks, and sh then failed on the \r
  (`set: Illegal option -`). The forms now save Unix line breaks. A task saved before this still
  has them: open it in the web UI and save it again.

## v0.40.3 (since v0.40.2)

### The assistant's model is v5, and it sees what passed tasks printed
- The assistant is now sent the end of what each passed task printed (while there is room), the
  run's counts by state ("23 tasks: 17 done, 6 unchanged"), and no longer a schedule's missed
  times among the recent runs. Before, it only saw failed tasks' output and invented the rest.
- The default model is now `gorun-qwen3-4b-v5-q4_k_m.gguf`, v4 trained further on real
  conversations: what common commands print (`df -h`, `docker ps`, `docker inspect`, `ss`, …) and
  how to summarise it, which tasks were unchanged and why, why others ran, and a wrong count put
  right from the run's record. It scores 84.7% on the held-out set, against v4's 81.5%, with
  summaries up from 87% to 99% and saying what a task printed from 71% to 100%; answers to general
  questions about gorun are still its weak spot. Pin v4 with `GORUN_LLM_MODEL` if you need it.

## v0.40.2 (since v0.40.1)

### The assistant's model is v4
- The default model is now `gorun-qwen3-4b-v4-q4_k_m.gguf`, v3 trained further on a production
  Gorunfile (load balancers, app servers, Postgres, Redis, schedules), a developer workstation,
  more task requests, changing a task's timeout, retries, dependencies or sudo in chat, and
  corrected answers about users, signed-in runs, schedules and models. It scores 83.1% on the
  held-out set, against v3's 78.0%; `gorun -serve` downloads it on the assistant's next question.
  Pin v3 with `GORUN_LLM_MODEL` if you need it.
- The evaluation scores a changed task as the chat's Save takes it, and `train.py` can continue
  from an earlier adapter with `--from-adapter`.

## v0.40.1 (since v0.40.0)

### Running tasks from the web UI needs a signed-in user
- Every run started from the web UI now needs a signed-in user, login set up or not, and records
  them as the run's web user: shown first in Live and History, and sent to OpenTelemetry as
  `enduser.id`. With no login yet, the Run page says to add a user on the Users page.
- A user an auth proxy names is no longer recorded unless gorun trusts them: `GORUN_ADMINS` lists
  its admins, and the new `GORUN_PROXY_USERS` its plain users, or `*` for anyone it names.
- The docs say who scheduled runs run as: the account `gorun -serve` runs as, with no web user.

## v0.40.0 (since v0.39.2)

### Keep the assistant's answers to train its model
- An admin can turn on capture on the Assistant page's new **Training data** page, or with
  `GORUN_ASSISTANT_CAPTURE=1`. Each answer, from the chat and Generate tasks, is kept in the
  history database (SQLite, Postgres or MySQL, through a new migration) with its prompt as sent,
  whether its tasks loaded or needed fixing, whether they were saved and how they ran after.
- Answers get 👍 and 👎. While capture is on, the Assistant page says so to everyone.
- **Export JSONL** downloads them in the training data's shape, with IP and e-mail addresses,
  keys and tokens replaced. Nothing leaves the machine otherwise. `training/README.md` shows how
  to pick the good ones for training.

## v0.39.2 (since v0.39.1)

### Scheduled runs use the latest Gorunfile
- `gorun -serve` loads the Gorunfile again before every scheduled run, so it runs what the file
  says then: edited on disk, pulled from git, or saved as a new version by another gorun on the
  same database. Before, it ran the copy loaded when the web service started or last saved. A
  Gorunfile that no longer loads, or no longer has the schedule, fails that run with the reason.
- `Scheduler.LoadLatest` does the same for programs built on the library.

## v0.39.1 (since v0.39.0)

### The database comes first in the docs
- The README, the web UI docs, the tutorial and the FAQ lead with `gorun -serve` keeping
  Gorunfiles in its database, every save a version; a Gorunfile kept as a file is for the
  terminal, scripts, CI and git. Nothing about how gorun runs has changed.
- The tutorial videos say "live" as in a live concert.

## v0.39.0 (since v0.38.0)

### Users and sign in for the web UI
- A **Users** page keeps users in the history database (SQLite, Postgres or MySQL, through a new
  migration), with bcrypt-hashed passwords. The first user added is an admin and turns the login
  on; admins add users or admins, set their passwords and delete them.
- With a login, anyone can still look and ask the assistant. Running tasks, editing the
  Gorunfile and schedules and deleting history need a user; managing users and the assistant's
  models needs an admin. Sessions last 7 days and end when the password changes.
- `GORUN_ADMIN_PASSWORD` signs in as `admin`, without the database too, and behind an auth proxy
  `GORUN_ADMINS` lists its users who are admins. With none of these, the web UI stays open as
  before, and the startup message says so.

### Switch models from the Assistant page
- A **Models** panel on the Assistant page lists gorun's own model and the downloaded ones. **Open**
  switches to one and loads it; **Close** frees its memory; **Delete** removes a downloaded one.
  The model opened last is used again after a restart, unless `GORUN_LLM_MODEL` names one.
- Opening and closing are refused while someone is using the assistant, or did in the last 5
  minutes, so the model doesn't change in the middle of someone's chat; **Open it anyway** does it
  regardless, once the answer being written is done.
- **Search** finds GGUF models on Hugging Face, with their licences, and downloads one in the
  background, checked against the SHA-256 Hugging Face publishes for it.

## v0.38.0 (since v0.37.2)

### A Docker image with the assistant's model built in
- `make docker` builds the web service image with llama.cpp and gorun's model inside (Debian,
  about 3 GB, the Dockerfile's `llm` stage), so the assistant answers its first question without
  downloading anything, and works offline. `make docker-slim` builds the default Alpine image,
  whose assistant needs `GORUN_LLM_URL`, since llama.cpp's Linux build doesn't run on Alpine.
- `gorun -pull-model` downloads the assistant's llama.cpp and model ahead of its first question.
- `GORUN_LLM_DIR` says where they are kept (default `GORUN_CACHE_DIR/llm`).

## v0.37.2 (since v0.37.1)

- gorun starts on Linux without libffi again. Since v0.36.0 it loaded `libffi.so.8` at start, for
  the assistant's llama.cpp bindings, and stopped when it was missing (Debian 11, minimal
  containers). gorun now uses a patched copy of `github.com/jupiterrider/ffi` in `third_party/ffi`
  that loads libffi the first time the built-in model is used, and the assistant says how to install
  it, before anything is downloaded.

## v0.37.1 (since v0.37.0)

- The Docker image builds again. `.dockerignore` left out `docs/`, which is also the Go package
  holding the docs the assistant searches, so no image was published for v0.37.0.
- The image includes libffi. Since v0.36.0, gorun on Linux loads `libffi.so.8` when it starts, for
  the assistant's llama.cpp bindings, and stops if it is missing. Most Linux distributions have it;
  the README says how to install it where they don't.

## v0.37.0 (since v0.36.1)

### Docker images from GitHub
- The release workflow now pushes the web service image to GitHub Container Registry
  (`ghcr.io/jenmud/gorun`) on every version tag. It needs no secrets. Docker Hub is still
  optional, set by `DOCKERHUB_IMAGE`.

### History in Postgres or MySQL
- `GORUN_DB_PATH` takes a `postgres://` or `mysql://` URL as well as an SQLite file, so several
  gorun processes and machines can share one history, Gorunfiles kept by `gorun -serve` included.
  The startup message and logs hide the URL's password.
- The tables come from numbered migration files for each database, built into gorun and applied
  on open under a lock, and recorded in `schema_migrations`. An SQLite file from an older gorun
  is upgraded in place.
- `history.Open` takes the same URLs, for programs built on the library.

### Live lists runs as History does
- The Live page lists runs newest first, as History does; it listed them oldest first. History
  now always lists a run's servers in the order the run planned them, which Postgres and MySQL
  didn't promise.

### Picking a bundle's tasks
- The web UI's bundle forms, and the Config page's server group forms, list the Gorunfile's tasks
  and bundles to pick from, and show the picked ones as labels, in run order, each with a ×. Before,
  they were typed into a comma separated field.

## v0.36.1 (since v0.36.0)

- The macOS and Windows builds work again. The vendored `libffi` libraries they embed were left
  out of the repository by `.gitignore`, so v0.36.0 has no release binaries, and the module
  doesn't build for those systems.

## v0.36.0 (since v0.35.0)

### An assistant in the web UI (experimental)
- `gorun -serve` has an **Assistant** tab: a small language model that runs on your own machine.
  It explains failed runs, summarises runs, answers questions about the loaded Gorunfile, and
  writes tasks and schedules. A failed run on Live and History has an **Ask the assistant** link.
- The built-in model is gorun's own fine-tune of Qwen3 4B Instruct (Apache 2.0),
  `jenmud/gorun-qwen3-4b-GGUF`, about 2.5 GB. The first question downloads it and llama.cpp into
  gorun's cache folder. It runs on the GPU when there is room and on the CPU otherwise; the
  Model panel shows where, and how fast. Questions from many users wait in one queue.
- Tasks it writes are small, one step each, with a `check` and a `verify`; a bigger job becomes
  small tasks chained with `depends_on`. It writes `[[schedule]]` entries too, and changes an
  existing task or schedule by writing it again under the same name. Every reply is checked to
  load, and sent back to the model to repair when it doesn't. **Save** puts it in the Gorunfile.
- Questions about gorun carry the best-matching sections of its docs, embedded in the binary.
  A new [FAQ](docs/faq.md) answers the common ones.
- Your env vars and template variables are never sent to the model. `GORUN_LLM_MODEL` points at
  another GGUF file or URL; `GORUN_LLM_URL` at a server such as Ollama, with an amber warning
  when that server isn't on this machine.
- It is experimental and needs much more training: it writes working tasks about 8 times in 10
  on held-out tests, but can still make up options. Read everything it writes.
- `-generate` writes tasks from the command line with the same model.

### Gorunfiles in the database
- Started without a Gorunfile, `gorun -serve` keeps Gorunfiles in its history database, starting
  with one called `default`, and every save is a new version. The **Gorunfiles** page creates,
  opens and deletes them, and one can use another's tasks with `include = ["stored::base"]`.
- **Export** downloads a Gorunfile as a zip, one file per task; **Import** takes a Gorunfile or a
  zip, checked to load before anything changes.
- `gorun -serve -live` shows only Live, History and the Assistant, to watch runs from elsewhere.

### Fixes
- A task that timed out over SSH closed the server's whole connection, so the server's other
  tasks, running alongside it or after it, failed with "use of closed network connection". Only
  the timed-out task's session is closed now.
- The Live page could deadlock `gorun -serve` with a stored Gorunfile open.
- Local tasks run from the web UI.
- ctrl-c stops `gorun -serve` while the assistant is answering.

## v0.35.0 (since v0.34.0)

### A Docker image for the web service
- A `Dockerfile` runs `gorun -serve` on Alpine, with a static binary. It is about 56 MB on amd64
  and runs as a non-root user. Configure it with the `GORUN_*` variables. `GORUN_FILE` names an
  optional Gorunfile; without one, only the Live and History pages run.
- `.github/workflows/docker.yml` publishes linux/amd64 and linux/arm64 images to Docker Hub on
  version tags, once the `DOCKERHUB_IMAGE` repository variable is set.

## v0.34.0 (since v0.33.0)

### OpenTelemetry logs, and nothing lost on exit
- The instrumented build now sends gorun's log lines as OpenTelemetry logs, with the trace and
  span they belong to. The docs said it did, but only traces and metrics were sent.
- gorun flushes traces, metrics and logs before it exits. A one-shot `gorun -r` run used to lose
  its `gorun.run` span, and the last logs and metrics, because the SDK only flushed on a signal.

## v0.33.0 (since v0.32.0)

### `gorun -serve` without a Gorunfile only watches
- Started without a Gorunfile, the web UI shows only **Live** and **History**, for runs started
  elsewhere. Run, Tasks, Bundles, Schedules and Config don't exist: they aren't in the menu,
  and their pages and forms answer 404.
  Task and schedule names in History are plain text, since their pages aren't there. Before, it
  showed every page and asked you to load a Gorunfile on the Config page. The startup message
  says `Gorunfile  none: only the Live and History pages, for runs started elsewhere`.

### Install the latest release, and say which
- The install script installs the latest release on every machine. The instrumented build is
  only published for Linux x86-64; elsewhere the script used to build master from source, which
  reported version 0.1.0. It now installs the standard prebuilt binary instead, and builds from
  source only when there is none, stamping the release's version in.
- When GitHub's API won't say which release is the latest (it limits how often it answers),
  the script asks the release page instead of building master.
- `gorun -version` no longer falls back to a hard-coded 0.1.0. A release says its tag; a build
  with `go install ...@v1.2.3` or in a clone at a tag says that version; any other build says
  `devel` and its commit.
- `make build` stamps the version from `git describe` (`v0.32.0`, or `v0.32.0-3-g1a2b3c4` between
  tags). A test fails if a release build, the install script or the Makefile stops stamping it.

## v0.32.0 (since v0.31.0)

### Web UI: Live and Run are separate pages
- The front page is now **Live**: the stats, recent runs and the dashboard of what is running,
  from the web UI, the terminal or a schedule. Picking servers and tasks moved to its own **Run**
  page at `/run`, with the servers, bundles and tasks side by side. Starting a run goes to Live;
  a run that can't start stays on Run with the reason. "Run this bundle" links open `/run`.
- The live dashboard keeps up with big fleets: task events now update open pages at most four
  times a second, as copy progress already did, instead of once per event. A 42-server run sent
  690 whole-dashboard updates and left a browser about ten seconds behind; it now sends about 50.
  A run still appears, and finishes, at once.

## v0.31.0 (since v0.30.0)

### Vim keys and / to filter, on every screen
- The picker no longer filters as you type. Press **/** to filter, then type; **enter** keeps
  the filter and **esc** clears it. The search box above the servers is gone: the filter shows
  on the counts line. **/** also filters the Groups tab, the history's runs and an opened run's
  servers and tasks, the live view's servers, and the `--list-*` trees.
- Every screen takes vim keys as well as the plain ones: j/k, h/l, gg/G, ctrl+u/ctrl+d for half
  a page, H/L and ctrl+w h/l/w for panes, gt/gT for tabs, and 1 to 5 to jump to a tab. The
  arrows, pgup/pgdn, home/end, tab and shift+tab still work.
- The filter's matches are picked out in every list: server names and addresses, task and
  bundle names and descriptions, run titles, IDs and hosts. The row under the cursor keeps them
  picked out too.
- Selecting works the same everywhere: **alt+s** selects all and **alt+d** deselects all. On the
  servers they select every shown server (alt+s again deselects them); in the tasks pane they tick
  and untick the server's tasks; on Bundles they check and uncheck every bundle shown. The Servers
  tab's help is two lines: the first selects, the second moves.
- Each tab shows its number before its name (`1 Servers │ 2 Tasks │ …`), the key that goes to it.
- **?** opens the help, as ctrl+k does. The help lists each vim key next to its plain key, and
  scrolls with j/k when it is taller than the screen. The live view has a help too.
- **Removed:** `scripts/ansible2gorun.py`, the Ansible converter, with its tests and the
  `scripts/testdata/ansible-demo` example.
- **Changed:** select all shown servers moves from ctrl+a to **alt+s**, clear the selection
  from ctrl+d (which now moves half a page) to **alt+d**, and tick and untick a server's tasks
  from alt+t and ctrl+x to **alt+s** and **alt+d** in the tasks pane.
  A single **g** no longer jumps to the top; use **gg** or home.

## v0.30.0 (since v0.29.0)

### Writing a Gorunfile from Go
- `Config.Encode(w)` and `Config.Marshal()` write a config as a Gorunfile, the inverse of `Load`:
  settings, vars, envvars, ssh, tasks, bundles, server groups, schedules, and a
  `[servers.hosts.<name>]` table per server in `Config.Servers` order. Keys are sorted and empty
  values left out, so the output is stable and minimal; values are written exactly as they are,
  never filled in or expanded. A program that loads a task library and adds servers from its own
  inventory can show, save or diff the Gorunfile, and load the text to run it.
- The TOML tags on `Config`, `Task`, `Copy`, `Bundle`, `ServerGroup`, `Schedule`, `Server` and
  `SSH` gain `omitempty`/`omitzero`. Reading a Gorunfile is unchanged.

## v0.26.0 to v0.29.0 (since v0.25.0)

### Copies: permissions and ownership
- A copy takes `mode` (or `perm`), an octal permission such as `0644`, and `owner` and `group`.
  The mode applies to a copied file, or to each file in a copied folder. Owner and group are set
  with `chown`; with `sudo = true` on the task they run under `sudo -n`.
- `mode` was documented before but ignored, so copied files kept their local permissions. It now
  takes effect. A mode that isn't octal fails when the task is filled in.
- `check_copies` also compares the target's mode, owner and group, so a change to only the
  permissions copies the file again. The output says what differs, such as
  `changed  /etc/app.conf (mode 0640 wanted, rw------- found)`.
- Task summaries in every view show the settings after the destination, such as
  `app.conf → /etc/app.conf (mode 0640, owner nobody, group nogroup)`.
- The web form takes `mode=0640`, `owner=name` and `group=name` after a copy's destination.

### Converting Ansible
- `scripts/ansible2gorun.py` converts an Ansible inventory and playbooks into a Gorunfile. Tasks
  it can't convert are kept and fail on purpose, and are listed in the output. It doesn't handle
  Ansible facts yet. See `scripts/testdata/ansible-demo` for an example it converts in full.

### Search
- The Tasks and Bundles tabs of the TUI filter the tree: press **/**, type, then **enter** to keep
  the filter or **esc** to clear it. A task matches on its name, description, command, copies,
  check and verify.
- The web Tasks and Bundles pages search more of each task or bundle, match every word typed, and
  show how many are shown. **esc** clears the box.

### Fixes
- `copy` ignored a copy's `mode`, as above.
