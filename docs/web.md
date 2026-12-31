# The web UI

`gorun web` is the main way to use gorun. It keeps your Gorunfiles in its history database,
shows the tasks, bundles, schedules and run history, runs tasks on servers, adds and edits them,
and fires the schedules while it runs. It is the long-running host for [schedules](schedules.md).

```bash
gorun web  # open http://localhost:8080: the Gorunfile in this folder, or with
                          # none, Gorunfiles kept in the history database
gorun web -f Gorunfile  # run and edit a Gorunfile kept as a file elsewhere
gorun web --live        # watch only: Live, Stats, History and Assistant
```

Started **without a Gorunfile**, as it is meant to be, it keeps Gorunfiles in its history
database (`GORUN_DB_PATH`: SQLite, Postgres or MySQL, see [storage](storage.md)), so they last
across restarts, every save is a version, and every gorun on a shared database sees them. It can
keep several, each with a name:

- **The first start** saves a starter Gorunfile called `default`, with only a title. Add servers,
  tasks, bundles and schedules on their tabs under Set up, or have the [assistant](#assistant) write and
  change tasks.
- **Set up → All Gorunfiles** lists them. **Open** one, and the Run, Tasks, Bundles, Schedules,
  Config and Assistant pages show it; the menu names the open one. **Create and open** adds a new
  one, and **Delete** removes one that isn't open and no other includes. Gorun starts on the one
  saved most recently.
- **Every one's schedules run**, whichever is open.
- **Every save** is kept as a new version. The startup message names the open one:
  `Gorunfile  web, kept in the history database (version 3), and 2 more whose schedules also run`.
- **Sharing tasks**: a Gorunfile can use the tasks and bundles of another kept here by including
  it, `include = ["stored::base"]`. Like a [git include](gorunfile.md#tasks-from-a-git-repository), only tasks and
  bundles come along: `base`'s servers, groups and schedules stay its own. It is live, so editing
  a shared task (from either Gorunfile) changes it for every Gorunfile that includes `base`.
  `stored::` includes only load in `gorun web`.
- **Only in the database**: runs, the editor, the assistant and the schedulers read them from
  the database, and no file is written for them. An edit is checked to load before it is saved,
  so a broken one never becomes a version. A stored Gorunfile can include only other stored ones
  (`stored::<name>`): local and git includes need a folder, and it has none. An imported zip's
  other files, its scripts and config files, are kept with it, and its tasks run in a folder that
  holds them (see [Config](#config)); without them, relative paths such as a copy's `src` are
  relative to the folder gorun was started in, so use absolute paths.
- **Import and export**: Set up → Settings imports a Gorunfile into the open one, a checked-out folder
  of one (pick the folder, then its Gorunfile), or a zip, and exports it as a zip with each task
  and bundle in a file of its own; see [Config](#config). Each Gorunfile's saved versions, with
  what changed between two of them, are on the **Gorunfiles** page under **Versions**.
- **Set up → Settings** names the open one, with **Switch or create**, **Export as zip** and
  **Import**. It has no file browser: to use a Gorunfile file as it is, start
  `gorun web` in its folder (or `gorun web -f FILE`); to bring one into the database, import it.

Started **with a Gorunfile**, the service runs and edits that file instead, and keeps no
Gorunfile in its database: useful when the file lives in git, next to the scripts it copies.

With **`--live`**, or if the history database doesn't open, the service only watches, and the
stored Gorunfiles are left alone, schedules included. The menu then has just **Live**, **Stats**,
**History** and **Assistant**, for runs started elsewhere, such as `gorun run` in a
terminal that reaches the same NATS server. The pages that need a Gorunfile (Run, Tasks, Bundles,
Schedules and Config) don't exist: they aren't in the menu, and their addresses answer 404.

Once it is listening, gorun prints where to find it and what it
started:

```
gorun is serving on http://localhost:8080 (listening on :8080, all interfaces)
  Gorunfile  /abs/path/Gorunfile, 2 schedules, scheduler running
  NATS       embedded server at nats://127.0.0.1:4222, events on gorun.events
  history    /home/u/.gorun/gorun.db
  log        /home/u/.gorun/gorun.log
Press ctrl+c to stop.
```

If the address is taken, it prints `gorun: listen <addr>: <err>` and exits with status 1.

## Start it

| Setting | Default | What it does |
|---|---|---|
| `GORUN_ADDRESS` | `:8080` | address to listen on |
| `GORUN_ADMIN_PASSWORD` | unset | a password that signs in as `admin`; unset, the first start generates one, see [signing in](#signing-in) |
| `GORUN_ADMINS` | unset | users an auth proxy signs in who are admins |
| `GORUN_DB_PATH` | `~/.gorun/gorun.db` | history database: an SQLite file, or a `postgres://` or `mysql://` URL (see [storage](storage.md)) |
| `GORUN_NATS_CLIENT_URL` | none | a NATS server to use; when it is on this machine and not running, the embedded server starts there |
| `GORUN_NATS_SERVER_CONFIG` | none | a NATS server config file for the server the web service starts |
| `GORUN_EVENT_TOPIC` | `gorun.events` | the NATS subject run events go to |
| `GORUN_SKIP_NATS` | unset | never start or use NATS |

The web service starts its own NATS server on `127.0.0.1:4222` when nothing answers there, so live
updates and history work with no setup. The **live** dot in the header shows it is connected;
hover it for how NATS is reached:

- `embedded`: this web service started the server. It stops when `gorun web` exits.
- `external`: an existing server, named by `GORUN_NATS_CLIENT_URL` or already running on the
  default address.
- `off`: no connection, with the reason (for example `GORUN_SKIP_NATS` is set). Runs and live
  updates are off.

**Set up → Settings** has a NATS panel with the same facts: the mode, the address, the config file
the embedded server was started with (or the defaults), and how many clients are connected to it.

```bash
# use a NATS server that's already running
GORUN_NATS_CLIENT_URL=nats://nats.internal:4222 gorun web

# start the embedded server on the LAN, with its own config
printf 'host: "0.0.0.0"\nport: 4222\n' > nats.conf
GORUN_NATS_SERVER_CONFIG=nats.conf gorun web
```

The embedded server stops when `gorun web` exits.

While runs are going, the header of every page shows how many, with their tasks done and a bar
that moves while they work, linking to **Live**; it hides when none are. On Live, an unfinished
run's progress bar moves and its running tasks pulse, so a long task still shows it is working.

Every date and time in the web UI (History, Stats, Schedules, saved Gorunfile versions, users,
training data) shows in your browser's time zone. **Times in**, in the menu at the top right, picks another zone
for every page at once; hover a time to see it with seconds and the zone. The browser remembers
the pick, and **browser** at the top of the list goes back to following the browser's zone.

## Signing in

**Running tasks always needs a signed-in user**, so every run started from the web UI records who
started it (its **Web user**, shown first on the run in Live and History, and sent to
OpenTelemetry as `enduser.id`).

### The first time you start gorun web

When nobody is an admin yet, `gorun web` makes a user called `admin` and prints a generated password
where it starts:

```
There is no admin yet, so gorun made one. Sign in at http://localhost:8080/login with:
  name       admin
  password   k7pq-2mxd-w4ra-n6tz
It asks you to choose your own password. Until you do, each start makes a new one.
```

1. Find the password. In Docker it is in the container's output: `docker logs gorun`, or
   `docker compose logs gorun`, where `gorun` is the container's or the service's name.
2. Press **Sign in** and use `admin` and that password.
3. Choose your own password. Nothing else can be changed until you do.

The password shows only there: it is not in the log file, and the history database keeps only its
hash. If you lose it before you have chosen your own, restart gorun and use the new one it prints.

gorun does this only when there is no admin. It leaves everything as it is when a user on the Users page
is an admin, or when `GORUN_ADMIN_PASSWORD`, `GORUN_ADMINS` or `GORUN_PROXY_USERS` is set. A gorun you
upgrade that never had a login gets one the next time it starts.

### Ways to sign in

Any of these can be used together.

**Users.** An admin opens the **Users** page and adds more
users there, each a plain user or an admin, sets their passwords and deletes them. Users are kept
in the history database, whichever it is (SQLite, Postgres or MySQL, see [storage](storage.md)),
with their passwords as bcrypt hashes; every gorun on the same database shares them.

**An admin password**, set in gorun's environment (never in the Gorunfile), signs in as `admin`:

```bash
GORUN_ADMIN_PASSWORD="$(cat ~/.gorun/admin-password)" gorun web
```

It works without the history database, and keeps a way in if every admin forgets their password.

**An auth proxy** such as oauth2-proxy or Authelia: list its users who are admins in
`GORUN_ADMINS=alice,bob`, and those who are plain users in `GORUN_PROXY_USERS=sam,kim`, or
`GORUN_PROXY_USERS=*` for anyone the proxy signs in. gorun trusts the user the proxy names in
`X-Forwarded-User`, `X-Auth-Request-User` or `Remote-User`, so gorun must be reachable only
through the proxy: anyone who can reach it directly can send that header. A name the proxy sends
that neither lists is not signed in, and is never recorded on a run.

With a login on, anyone may still look: the Live, History, Tasks and other pages, and asking the
assistant. Changes need **Sign in**, at the top right. Until then the header says **view only**
and every button, form and field that would change something is disabled on every page and tab,
with a tooltip saying why (Stop and Clear finished on Live, deleting runs in History, editing the
Gorunfile, saving what the assistant wrote, and so on). The same goes for admin actions for a user
who isn't an admin, and for **Run now** without a signed-in user:

| | Anyone | User | Admin |
|---|---|---|---|
| Look at every page, ask the assistant | yes | yes | yes |
| Start runs (recorded as theirs) | | yes | yes |
| Cancel runs, save tasks the assistant wrote, edit the Gorunfile and schedules, delete history | | yes | yes |
| Open, close, delete and download the assistant's models | | | yes |
| Add users, set their passwords, delete them | | | yes |

A form sent without signing in goes to the sign in page. A session is a cookie that lasts 7 days.
It is signed with a key kept in the history database (or, without one, made from the admin
password), so it survives a restart, and it ends when that user's password changes or they are
deleted. A wrong name or password waits a second. An admin can't delete themselves, so one is
always left.

The startup message's `login` line says which of these is on. Serve over HTTPS (a proxy in front
is the usual way) so passwords and cookies aren't sent in the clear; the cookie is marked
`Secure` when gorun sees HTTPS or `X-Forwarded-Proto: https`.

> **If the history database doesn't open**, no user can be kept, so there is no login unless
> `GORUN_ADMIN_PASSWORD` or an auth proxy gives one, and anyone who can reach the port can edit the
> Gorunfile. The startup message's `login` line says so.

> **To keep the web UI off the network** set
> `GORUN_ADDRESS=127.0.0.1:8080` and reach it over an SSH tunnel:
> `ssh -L 8080:127.0.0.1:8080 you@gorun-host`.

## Running in Docker

The image runs `gorun web` on port 8080. Configure it with the variables above, plus `GORUN_FILE`,
the Gorunfile to load. Without one the service uses the Gorunfile kept in its history database, so
keep `/var/lib/gorun` in a volume.

```bash
docker build -t gorun .

# no Gorunfile: the one kept in the history database, in a named volume
docker run --rm -p 8080:8080 -v gorun-data:/var/lib/gorun gorun

# watch only: live and history
docker run --rm -p 8080:8080 gorun --live

# with a Gorunfile, kept in ./Gorunfile on the host, and history kept in a named volume
docker run --rm -p 8080:8080 \
  -v "$PWD/Gorunfile:/etc/gorun/Gorunfile" -e GORUN_FILE=/etc/gorun/Gorunfile \
  -v gorun-data:/var/lib/gorun gorun

# join a NATS server that's already running, instead of starting one
docker run --rm -p 8080:8080 -e GORUN_NATS_CLIENT_URL=nats://nats.internal:4222 gorun
```

The image is Alpine with gorun, and it runs as the `gorun` user. Its state lives in
`/var/lib/gorun`: the history database, the log and git include checkouts. Mount that folder to keep
them. Local tasks run with the image's `/bin/sh`. Tasks over SSH need a key
without a passphrase mounted into the container, readable by the `gorun` user, with the servers'
`identityfile` naming it.

> **Signing in.** The first start prints a password for `admin`: `docker logs gorun` shows it, with your
> container's name. To set your own from the start, pass `-e GORUN_ADMIN_PASSWORD` (see
> [signing in](#signing-in)). A published port lets anyone who can reach it look at every page, so
> publish it only on a trusted network, for example `-p 127.0.0.1:8080:8080`.

### Secrets in Docker

Save them on the [Secrets](#secrets) page, or in a terminal:

```bash
docker exec -it gorun gorun secret set DB_PASSWORD   # the first gorun is the container's name
```

The key that encrypts them, and the webhooks and assistant's API key, is `/var/lib/gorun/gorun-secret.key`, so it is on the volume with the
database and survives a new container. Back it up with the volume.

To keep the key away from the data, make one with `openssl rand -base64 32 > gorun-secret.key`, mount
it readable by the `gorun` user, and name it in `GORUN_SECRET_KEY_FILE`, before gorun first starts:

```yaml
services:
  gorun:
    image: ghcr.io/jenmud/gorun:latest
    ports: ["127.0.0.1:8080:8080"]
    environment:
      GORUN_SECRET_KEY_FILE: /etc/gorun/gorun-secret.key
    volumes:
      - gorun-data:/var/lib/gorun
      - ./gorun-secret.key:/etc/gorun/gorun-secret.key:ro
volumes:
  gorun-data:
```

With the history in Postgres or MySQL, do this too, or keep `/var/lib/gorun` on a volume: the key is
then made in its `.gorun` folder, and without a volume it is lost with the container.

### With the assistant's model built in

The default image has no model: llama.cpp's Linux build needs glibc, which Alpine lacks, so its
assistant only works with `GORUN_LLM_URL` pointing at a model server. The Dockerfile's `llm` stage
builds a Debian image instead, with llama.cpp and gorun's model already inside, so the assistant
answers its first question without downloading anything, and works offline:

```bash
docker run --rm -p 127.0.0.1:8080:8080 -v gorun-data:/var/lib/gorun ghcr.io/jenmud/gorun:llm
```

Each release publishes it as `X.Y.Z-llm` too (see [below](#publish-from-a-release)), with the
model that release uses. To build it yourself: `make docker`, or
`docker build --target llm -t gorun:llm .`.

The image is about 3 GB, most of it the model. The model is in `/opt/gorun/llm`
(`GORUN_LLM_DIR`), outside the `/var/lib/gorun` volume, so mounting a volume doesn't hide it.
Without a GPU it runs on the CPU, which is slower: a short answer takes several seconds, and the
first loads the model, about 5 GB of memory with its context (`GORUN_LLM_CONTEXT`). The build downloads llama.cpp and the model with
`gorun pull-model`, checked against the same digests as a download in the web UI, and keeps them in
a Docker build cache, so rebuilding after a code change doesn't download them again.
`make docker-slim` builds the default image.

#### On an NVIDIA GPU

The `llm` image runs the model on an NVIDIA GPU when the container is given one. It holds the
Vulkan loader and the libraries NVIDIA's Vulkan driver needs, and points Vulkan at the driver's
EGL library, which works without an X display, as on a server. The host needs the NVIDIA driver
and the [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/);
the image asks the toolkit for the graphics part of the driver (`NVIDIA_DRIVER_CAPABILITIES`),
which Vulkan needs. Then hand the container the GPU:

```bash
docker run --rm --gpus all -p 127.0.0.1:8080:8080 -v gorun-data:/var/lib/gorun ghcr.io/jenmud/gorun:llm
```

or in Docker Compose:

```yaml
services:
  gorun:
    image: ghcr.io/jenmud/gorun:llm
    ports: ["8080:8080"]
    volumes: ["gorun-data:/var/lib/gorun"]
    deploy:
      resources:
        reservations:
          devices:
            - driver: nvidia
              count: all
              capabilities: [gpu]
volumes:
  gorun-data:
```

The Assistant page's **Runs on** row then names the GPU. The first answer after a start is slow
(about 20 seconds on an RTX 2060) while the driver compiles its shaders; it keeps them under
`/var/lib/gorun`, so with that on a volume a restart doesn't pay it again. After that a question
is read in well under a second. If it says the CPU, check what Vulkan
sees from inside the container: `docker exec -u root <container> sh -c 'apt-get update && apt-get install -y vulkan-tools'`,
then `docker exec <container> vulkaninfo --summary`. AMD and Intel GPUs need Mesa's Vulkan
drivers, which the image leaves out: build on it with `mesa-vulkan-drivers` installed and
`/dev/dri` passed in.

### Build your own image

Build from a checkout of this repository, in its root (the build reads the whole folder, minus
what `.dockerignore` leaves out):

```bash
docker build -t gorun:dev --build-arg VERSION="$(git describe --tags --always)" .
docker run --rm -p 127.0.0.1:8080:8080 gorun:dev
```

`VERSION` is what `gorun version` reports. To build for
other machines as well, use buildx, which can build an image for several CPU types at once:

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t gorun:dev --build-arg VERSION=v0.34.0 .
```

A multi-platform build can't be loaded into the local Docker; add `--push` to send it to a registry
(see below), or build one platform with `--load`.

### Publish from a release

Every version tag `vX.Y.Z` builds both images for `linux/amd64` and `linux/arm64`: the default
Alpine one as `X.Y.Z`, `X.Y` and `latest`, and the one with the assistant's model built in as
`X.Y.Z-llm`, `X.Y-llm` and `llm`. The workflow is `.github/workflows/docker.yml`. It always pushes
to GitHub Container Registry, with the built-in token and no setup:

```bash
docker pull ghcr.io/jenmud/gorun:latest  # Alpine, about 60 MB
docker pull ghcr.io/jenmud/gorun:llm     # Debian, with the model, about 3 GB
```

The first push creates the package as private. To make it public, open the package's settings on
GitHub and change its visibility.

To also push to Docker Hub, set the repository variable `DOCKERHUB_IMAGE` to `youruser/gorun`, and
add the secrets `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` (a Docker Hub access token). Then the same
tags go to Docker Hub too.

To push by hand, sign in to the registry, tag the image, and push it:

```bash
docker login
docker tag gorun:dev youruser/gorun:0.34.0
docker push youruser/gorun:0.34.0
```

## The pages

The header holds **Live**, **Run**, **Map**, **History**, **Stats**, **Set up**, **Check**, **Assistant** and **Help**.
**Set up** has a tab for each of its parts: [Get started](#get-started), Servers ([Config](#config)),
[Tasks](#tasks), [Bundles](#bundles), [Schedules](#schedules), the [Library](#library),
[Secrets](#secrets), Settings
([Config](#config)) and, for stored Gorunfiles, All Gorunfiles. **Check** has two: **Your servers** ([Doctor](#doctor)) and
**Your Gorunfile** ([Lint](#lint)). The open stored Gorunfile's name sits after Help and opens the Gorunfiles
page, and a dot shows whether live updates are on (hover it for the NATS address).

The button at the top right, with your name on it once you are signed in, opens a menu: light or
dark, the time zone, Webhooks, Users (for admins), GitHub and signing out. **Look** is dark
until you pick light, or as this device is set; the browser remembers.

Every task and bundle name in the UI is a link to its card. The link opens the card and scrolls to
it, so you can click through from a schedule to its target, from a bundle to its tasks, or from a
task to the bundles that include it.

### On a phone

The header and a page's section tabs stay at the top while the page scrolls, on any screen.
Every page works on a phone or tablet. Below 1024px wide the pages used most move to a bar at the
bottom, and its **Menu** button opens the rest, with light or dark, the time zone picker, signing
in, Webhooks, Users and GitHub. The Set up and Check tabs scroll sideways in one row. History puts each run's start time, servers and tasks under its title,
Schedules scrolls sideways, and on Stats a tap on a chart shows its numbers (a tap elsewhere or a
scroll hides them). Form fields use 16px text on a touch screen, so the phone doesn't zoom in when
one is tapped.

### Help

**Help**, the last item in the menu, teaches the web UI step by step: get started with the wizard, open a Gorunfile, add a
user, servers and a task, write it in the editor (with vim keys and template completion), raw
mode, bundles, the guided New Gorunfile form, the task library, Doctor and Lint, running and
watching a run, History, schedules, the assistant, webhooks and using it on a phone. Each step has a
screenshot or a short animated clip of the real page; click one to enlarge it. Below the steps
are cheat sheets to keep coming back to: templates, task settings, servers, groups and bundles,
files to copy, cron patterns, starting `gorun web` and secrets, and the editor's keys in normal
and vim mode.

The search box at the top (`/` focuses it) keeps the steps, sheets and lines that have every word
typed, so `cron weekdays` finds the pattern for weekdays. The **?** next to each page's title, on
an edit form's Form/Raw switch and on each editor's bar opens that part of the Help page. The
help is built into gorun and works offline.

### Get started

**Set up → Get started** (`/setup`) walks someone new through their first run in three steps.
Live offers it while the open Gorunfile has no server reached over SSH.

1. **Add your first server**: its address (`host` or `host:port`), which is enough when `ssh` to it
   already works; a name, the SSH user and the private key when it needs them
   ([how gorun finds your login](gorunfile.md#how-gorun-finds-your-login)); and its **Distribution** (Ubuntu, Rocky, Alpine, ...), so
   tasks use its package manager; leave it on *Detect* and the next step reads it. It is saved to
   the Gorunfile at once. A server already in the Gorunfile can be picked instead.
2. **Check gorun can reach it**: runs [Doctor](#doctor) on that server and shows each check, with
   how to fix what failed. With *Detect*, it then shows the distribution it read, with **Keep it in
   the Gorunfile** to write it as the server's `distro`, or a list to pick from when it couldn't
   read it.
3. **Run a sample task**: adds a `hello-gorun` task that prints the server's hostname, `uname -srm`
   and `uptime`, runs it on that server alone, and shows what it printed, with a link to the run
   in History. Like any run, it needs a signed-in user.

### Live

The front page (`/`) shows what is running now: runs started from the Run page, from the
terminal, or by a schedule. The panel at the top says in words how things are going, with a ring
that fills as tasks finish, over numbers: runs going, servers busy and tasks running at this moment, the tasks done of the running runs, the failed
tasks on the page, and the runs finished. **Needs attention** lists every failed task and every
server that could not run, each linking to its run, with **ask why** to start the assistant on it.

With a bundle [checked regularly](#bundles), a line under the panel says how your servers are: *All 4 servers
are as they should be*, or *web-2 needs 2 changes*, with when gorun last looked and when it looks next, which servers it couldn't
reach and how many steps have no check. Click it for those servers' steps, then **Run 2 changes** to put
them right; gorun looks again when that run ends. If those servers have steps without a check, they run too,
and the button counts them. These checks aren't listed as runs here, but each one is in History.

Running runs come first, under **Running now**, then **Finished**. A running run shows how long it
has been going and, once a run with its title has finished before, how long it usually takes and
about how long is left; it turns amber once it is over. A running task shows its time too, and a
finished task that took more than twice its usual time is marked **slow** (the usual times are the
medians of the last 50 finished runs in History).

Open a run for a line per server: its name, the step it is on (*Step 2 of 4: Install nginx*), a dot per
step and the time so far, or how long it took. Click the line for the steps, numbered in the order they run.
A number turns blue while its task runs, then into a green tick, a red cross if it failed, or an amber dash
if it was skipped. Under each is how long it usually takes, the time so far while it runs, or how long it
took; a task gorun hasn't timed before shows no usual time. A server with a failed step opens by itself.

A failed step says **What went wrong**, with the end of what it printed, and the **Likely fix** when gorun
recognises the error. Fix the cause, then press **Try again from here**: that step runs again, then the ones
after it that didn't finish, in the same list. Steps that are done are not run again, even when the failed one
depends on them, so start a new run if you changed one of those. Other servers can still be running meanwhile.
A server that couldn't be reached has **Try again** instead. It runs from the Gorunfile as it is saved now,
which must be the one the run used, needs a signed-in user, and a dry run stays a dry run. Each try is a run
of its own in [History](#history). A server with two failed steps has the button on the first.

The bar under each run is split into done, failed, skipped and running tasks, and so is one on the line of a
server with more than 16 steps. A running task's bar fills by how long the task usually takes, so it is an
estimate, and it waits just short of the end until the task finishes. A task gorun hasn't timed before
shows a moving stripe instead.

**Find a run or server** keeps the runs whose title, id, servers, tasks or who started them match every word
typed, and **Failures only** keeps the runs with a failure; both stay set as the page updates.
Runs are listed newest first, and each run's servers in the order it planned them. Each run, server and
task starts collapsed. A task that is
uploading a file shows a bar with the size and rate, and a closed server shows the upload on its
line ([screenshot](screenshot-web-upload.png)). **Stop** cancels a run started from the web UI,
**Ask the assistant** opens the [assistant](#assistant) on that run, **History** opens a finished
run's saved copy, and **Clear finished** drops the runs that are over. **Start a run** opens the
Run page, and **Stats** the charts.

### Map

Every server, in an area for its group, joined by a wire to gorun and coloured by how its last run
went: passed, failed, stopped before its turn, or not run yet. Another server's failure in the same
run doesn't count against it, and a dry run (**Check only**) doesn't change its colour. While a run is
going its servers turn blue and the wires to their groups move; the page follows by itself.

- **Tap a server** for its card: address, groups, tags, its last five runs, **Run on it** and **Edit**.
  Its groups are outlined while the card is open.
- **Run on all** opens the Run page with every server of that group ticked. Links can do the same:
  `/run?server=web-1&server=web-2`.
- **A server in several groups** is drawn in the first one it lists, and named under *Also in this
  group* in the others. Servers in none are under *No group*.
- With more than eight servers, **Find a server** fades the ones whose name, address, tags or groups
  don't match.

Runs are matched to servers by name, from the newest 300 runs in the history.

### Stats

**Stats** (`/stats`) charts the history like a monitoring dashboard. Pick a range at the top (1h,
6h, 24h, 7d, 30d, 90d or all), or drag across any time chart to zoom into that stretch; the chip
that appears goes back. Filter the whole page by server, task, who started the run, how it started
(web, cli, tui, schedule or ci) or the run's title. The page refreshes every 30 seconds by
default (**Refresh** changes it or turns it off), and the address keeps the range and filters, so
a link opens the same view.

- Tiles: runs, success rate, failed runs, the median and slowest 5% run time, tasks run, servers
  and people, each with a sparkline and the change from the same length of time just before.
- **Runs** (by how they ended), **Run duration** (median and slowest 5%), **Success rate** and
  **Task outcomes** (changed, already in place, failed, skipped) over time. They share a
  crosshair; hover one for every series at that moment, and click a legend entry to hide a series.
- **Who runs it**: the signed-in web user, the CI user, or the account gorun ran as.
  **How runs start** and **When runs happen** (a weekday by hour heatmap in your time zone).
- **Servers** and **Tasks**: sortable tables with runs, failures (and a task's usual exit code),
  servers that could not run, average, p95 and max times, and a trend. Click a row to filter by it.
- **Recent failures**, **Slowest runs**, **What runs** (by title) and **Schedules**.

The charts read `GET /stats/data`, which takes the same query (`range`, or `from` and `to` in Unix
milliseconds, plus `server`, `task`, `who`, `trigger`, `title` and `tz` in minutes east of UTC) and
answers JSON.

### Run

The Run page (`/run`) asks three questions. **Where?** tick servers. **What?** pick **Their usual
tasks** (each server's own list), **A bundle** or **Tasks I pick**. **How?** pick **Normal**,
**Check only** or **Force**. The bar at the bottom sums it up; press **Run now**. It needs a signed-in user, recorded on the run (see [signing in](#signing-in)).

**What will run** follows the choices: a line for each server, with a dot per step and how long they usually
take. Click one for its tasks as numbered steps, in the order they run, with the ones another task needs
first. A usual time comes from past runs, so a task that hasn't run yet has none, and neither does the
total of a server with one. With more than six servers, those with the same steps share a line.

The run starts and the page moves to **Live** to watch it. **Force** runs every task even when its
[check](gorunfile.md#checks-run-only-when-needed) says there is nothing to do, and **Check only**
is a dry run that only runs the checks, so it is worth a look before a big change. On **Live** each step
then says **Already done** or **Will change**, each server's line says how many will (*2 of 4 steps will
change*, or *Nothing to change*), and the run is marked *check only*. **Run 4 changes** on the run does
them for real, on just the servers with something to change; what is already done is checked again and
skipped. A step without a check says **Will run**, as gorun can't tell whether it is done. Runs read the saved Gorunfile, so save first. A run that can't start stays
on the Run page and says why. A ticked server marked *no tasks of its own* needs tasks ticked too,
or some picked for it on **Servers**; the page links to its form.

Ticked tasks marked **Local** (`local = true`) run on this machine without a server ticked. Every
other task runs only over SSH, so it needs a ticked SSH server. The page names the tasks that need
**Local** ticked: ticked ones when the Gorunfile has no SSH server, and the ones a local task
depends on, which this machine would otherwise skip.

### Tasks

Every task with its command, settings, dependencies, the bundles that include it and the servers
that run it, slowest first by recent average. A task's card shows its **copies** (each file or folder and
where it goes on the server), its **check** and its **verify** under its command, folded like
it, with what each does; a task without them says so. The `check` and
`verify` badges mark the tasks that have them.

- **Add a task** begins from a common job or from **Blank**. Pick **Install a package**, **Install a
  service**, **Add a user**, **Copy a file** or **Make a folder**, and type the name: the task appears
  below as you type, with its check, command and verify. Change anything in it, then **Add task**.
  What is in the editor is what is saved, and from then on it is a task like any other, which gorun
  doesn't touch again. **More choices** has the task's name, the distribution it is written for, and
  such as a file's permissions. It doesn't use the assistant.
- **Blank** has a name and description, the command, then its check and verify side by side,
  its options (sudo, local servers only, depends on, timeout, retries), and the file to save
  into. **Files to copy** (with check copies) and **Variables** (vars and env vars) are folded
  sections, open when the task has some. **Depends on** is a dropdown of the other tasks: pick
  one and it becomes a chip (and leaves the list); its × takes it off. It is written to the file
  straight away.
- **Edit** on a task: change any of those. Clear a field to remove it. **Per distribution** has
  a part for each family (Ubuntu and Debian, RHEL and its rebuilds, Alpine, Arch) with its own
  command, check and verify: the task's `[tasks.<name>.<family>]` tables. A server runs the part
  for its distribution, and one with an empty part runs the task's own command. A part's other
  settings, such as its `sudo`, `timeout` or copies, are kept; edit those in Raw. Settings the form doesn't
  show, such as `cmd_file` or `raw`, are kept.
- **Vars** and **Env vars** are TOML, one `name = value` per line. Vars are what the task's
  [templates](gorunfile.md#task-variables) read as `{{ .vars.name }}`, and can be numbers,
  strings, lists or `[table]` sections. Env vars are exported to the command and must be quoted
  strings; write a secret as `TOKEN = "$REGISTRY_TOKEN"`, so the Gorunfile keeps only the name and gorun
  fills in the [saved secret](#secrets) when the task runs.
- **Files to copy** takes one copy per line: a local file or folder, `->`, and where it goes on
  the server, such as `scripts/stack-ok.sh -> /home/ubuntu/stack-ok.sh`. Start a line with
  `template` to render a Go template for each server. Local paths are relative to the Gorunfile.
  After the destination, add `mode=0640`, `owner=name` or `group=name` to set the permissions and
  owner (owner and group need the task's sudo). Those words always come last on the line.
  Copies of inline text (`content = ...`) can't be written this way, so the form says how many
  there are and keeps them.

The **Edit** dialog for an unsaved task has the same check, verify, vars and env vars fields.

#### The editor

The command, check, verify, files to copy, vars and env vars fields are code editors, with
colours for shell, TOML and Go templates, and line numbers. A task form's editor settings are
in one bar beside its Save button, for every editor in it; elsewhere each editor has its own bar
above it:

- **Keys**: **Normal**, or **Vim** for vim's keys and modes. In vim, `:w` (or `:wq`, `:x`)
  saves the form and `:q` cancels it: it leaves an edit for the page's list, and in an Add form
  it puts the fields back and closes the form. **Ctrl+S** saves in either.
- **Format**, above vars, env vars and raw TOML: edit them as **TOML**, **YAML** or **JSON**. The
  text is converted when you switch, and saved as TOML whichever you use. Comments are kept
  until you edit the text in YAML or JSON, which have no place for them; switching back to TOML
  without editing brings them back. Text that doesn't parse is marked under the editor, and the
  form isn't sent until it is fixed: saving says why in a message at the top of the window, and goes to the
  line that is wrong. So does a Gorunfile that parses but doesn't load, when the error names a line.
- **Line numbers**, to show or hide them.

The choices apply to every editor, and the browser keeps them.

Pasted text gets ordinary spaces: text copied from a web page often has invisible non-breaking ones, which
neither TOML nor a shell takes for a space.

In a field that takes [templates](gorunfile.md#task-variables), typing `{{` lists what can go
there: `if`, `range`, `with`, `else`, `end` and the other actions, the template functions (`index`,
`printf`, `len`, `eq`, …), the server's fields (`.Hostname`, `.SSH.User`, …), `.vars` and the
variables in scope. After a `.` it lists the keys under it, from the task's vars field as it is
now: `.vars.db.` lists the keys of the `[db]` table. Inside `{{ range .vars.backends }}`, `.` is
one backend, so `.` lists its keys; `{{ range $i, $b := .vars.backends }}` makes `$b` one, and
`{{ with .vars.db }}` and `{{ $d := .vars.db }}` work the same way. Typing the `}}` that closes
an `if`, `range`, `with`, `define` or `block` adds its `{{ end }}` after the cursor, unless one
already closes it. Picking `if`, `range` or `with` from the list writes the whole block, end and
all (`range $i, $v :=` and `if else` too): type the value, then Tab into the block.
`(index .vars.backends 0).` lists the keys of what the parentheses give, and `.OS.` the server's
distribution.

In Raw, and in the Gorunfile's own editor, the editor also knows the Gorunfile's keys. At the
start of a line it lists the keys of the table the cursor is in, the ones not set yet, with what
each does; a picked key is written with room for its value. After `=` it offers the values the
key takes: `true` or `false`, a log level, `safe` or `unsafe`, `skip` or `run`, a distribution,
and the tasks and `@bundles` for `depends_on`, `tasks`, `add_tasks`, `skip_tasks` and `target`.
After `[` at the start of a line it lists the tables, with the current task's parts per
distribution, `vars` and `envvars`, and after `[[` a schedule or a copy. `groups` offers the server
groups, `tags` the tags in use, and `ssh = {` the keys of a login. In the Gorunfile's own editor,
typing `new` offers a whole task, server, bundle, group or schedule to fill in with Tab. **Enter** or
**Tab** takes a suggestion, and **Ctrl+Space** asks for them anywhere. Point at a key to read what it does. The Help page lists every key under **Every Gorunfile option**.

#### Raw mode

Every edit form, for tasks, bundles, schedules, and on Servers, servers and groups too, has
**Form** and **Raw** above it. **Raw** shows the item as it is written in the Gorunfile, under its
own header (`[tasks.deploy]`, `[[schedule]]`), with every setting, including the ones the form
has no field for. Saving replaces the item with that TOML. It must be the one item, by the same
name: to rename one, add it under the new name and remove the old. Edits typed in the form
aren't carried over to Raw, or back. The browser remembers which one you used last.

**Find a task** searches each task's name, description, details, command, copies, check, verify,
dependencies, flags and source file. Every word typed must match, so `deploy sudo` finds the sudo
tasks that mention deploy. The count under the box says how many are shown, and **esc** clears it.

### Bundles

Each bundle, its tasks in order, and what it expands to, with **Run this bundle**.

**Find a bundle** searches each bundle's name, description, source file, the tasks it expands to,
and the bundles that use it, with the same word matching and count as the Tasks page.

- **Add a bundle**: name, tasks, description, file.
- **Edit** on a bundle: change its tasks and description.
- **Check regularly that servers still have this**, on both forms: gorun does a dry run of the bundle every day at
  07:00, or at the times you give as cron and a time zone, on the servers with its tasks in their own list, and never changes one. [Live](#live) shows the result
  and your webhooks are told only when a server newly needs a change
  ([more](gorunfile.md#know-when-a-server-has-changed)).

Tasks are picked from a list of the Gorunfile's tasks and `@bundles`, and shown as labels in the
order picked, which is the order they run. **×** on a label removes it; the filter box above the
list narrows it, and enter picks the first match. The server and server group
forms on **Servers** pick tasks the same way: a server's own tasks replace the ones from its groups
and `[servers]`, and with none picked it runs those. Without JavaScript the field is a comma separated list.

### Library

The task library: ready-made tasks (Docker, fail2ban, a firewall port, automatic updates, chrony,
the time zone, a package, a service, a user, a file, a folder, a disk alert, a server's facts), each with a check and a verify, written
for each distribution: Ubuntu and Debian, RHEL, Rocky, Alma and Fedora, Alpine, and Arch. **Tasks
for** at the top starts on **Every distribution**: an entry is added as one task with a
[part for each distribution](gorunfile.md#servers-with-different-distributions), and each server
runs its own part, so it fits a mix of servers. Pick a distribution to add only its commands and
list only the entries with tasks for it (see the table in
[running gorun](running.md#starting-a-gorunfile-and-the-task-library)); when gorun knows all
your servers run one distribution, the page starts on that one. **See and change it first**
opens an entry in **Add a task**. Or fill in its values here and **Add to the Gorunfile**: its tasks are saved into the file
you pick straight away, then listed on a server or in a bundle to run. A value that couldn't be
written safely into a command, such as one with a space or a `;`, is refused. The same as
`gorun add`.

### Secrets

Passwords, tokens and keys your tasks need, encrypted, so none is written in the Gorunfile.

- **Your Gorunfile needs these** lists the names the open Gorunfile uses that are neither saved nor
  in gorun's environment. Pick one to fill in its name.
- **Save a secret**: give it a name such as `DB_PASSWORD` and paste the value, which may have several
  lines. Then put `envvars = { DB_PASSWORD = "$DB_PASSWORD" }` in a task and use `"$DB_PASSWORD"` in
  its command.
- Each saved secret shows what uses it, with **Replace** and **Delete**. A value is never shown again,
  to anyone.

Saving, replacing and deleting always need a signed-in user, even with no login set up; anyone may
see the names. What you type travels to gorun over the network, so serve the web UI over HTTPS. The
same as [`gorun secret`](gorunfile.md#passwords-tokens-and-keys).

### Doctor

Tick the servers and **Check** them. Each is asked a few quick questions over SSH, with the keys
in your Gorunfile: can it log in, who as, which distribution, does `sudo` work without a
password, how full is the disk, how far off is the clock, is systemd (or OpenRC on Alpine) there, and
whether the release is one the library supports. It also fails a server for which a task with
parts per distribution has no part, since a run would stop there, and warns when a server's
`distro` names another family than the one it runs. A server on an older release, or a distribution
the library has no tasks for, gets a warning that names what is supported. The page lists the
supported releases, as the Library and the guided form do; see
[running gorun](running.md#starting-a-gorunfile-and-the-task-library) for the list. Nothing is changed.
Each problem says what to try. Below it are the errors and warnings from [Lint](#lint), such as tasks
with no check or verify. The same as `gorun doctor`.

### Lint

What `gorun doctor --no-ssh` finds in the open Gorunfile, most serious first: errors (a hanging `apt-get`,
a secret in the file, an unreadable key or file), warnings (a command that needs sudo without
it, tasks with no check or verify) and suggestions (a task nothing uses). A finding's name links
to the task or bundle, to fix it.

### Schedules

Each `[[schedule]]` with its target, timing, zone, status and next run.

- Times are stored in UTC and shown in the zone picked in the menu (**Times in**),
  which starts as your browser's.
- **Pause**, **Resume** and **Skip next run** act on one schedule. A paused schedule's runs are
  reported as missed, and `missed = "run"` catches them up once when it resumes.
- **Add a schedule**: pick a time zone, then either type a cron pattern or pick a one-off date and
  time. The picker starts on the browser's current time and is saved in UTC. Typing a cron pattern
  clears the picker, and picking a time clears the cron field.
- **Edit** changes the schedule in its file straight away. A schedule with unsaved changes must be
  saved or discarded first.
- The page refreshes every 30 seconds, and a running schedule shows *running*.

### Webhooks

Tokens that start runs with `POST /hooks/<token>`, each limited to the servers and Gorunfiles it
may run, and the calls they made; and the Slack, Discord, Microsoft Teams or other URLs gorun posts to when a
run starts, fails, finishes or changes something. Adding a token needs you signed in. See
[webhooks](integrations.md#webhooks).

### History

The **Timeline** at the top shows runs by time. Drag or swipe it, or use the arrow keys, and the runs
slide under a line that stays put; the one under the line is described below, and a tap on it opens
it. A bar is longer for a longer run, runs that overlap sit under each other, and long quiet
stretches are squeezed, so it isn't to scale. To the right of *now* is what the schedules run in the
next seven days, up to three times each, without paused ones. **Latest** goes back to the newest run. The days and times along the bottom are in
the timezone picked in the menu.

Rest the mouse on a run, or press **Time spent** under the timeline, to see where its time went: a row
for each server, the last to finish first, with its tasks where they ran and the three that took the
longest numbered. Tasks that ran at once sit under each other, a grey one found nothing to change, and a
gap is time spent connecting or waiting. Runs saved by gorun v0.71.0 and earlier have no start times, so
their tasks are drawn one after another.

Below it is every run, newest first, with its title, when it started, how long it took and the result. A run
has each server's tasks, slowest first; open a task for its exit code, duration, command, stdout,
stderr, env vars and vars.

A failed run shows a **Likely fix** under each error gorun recognises, as `gorun why` does. **Run
again on the failed servers** starts a new run on only those servers, with each one's tasks that
failed, were skipped or never started, and what they depend on. It uses the Gorunfile as it is saved
now, so fix the task first. The button is there when the run used the open Gorunfile, and needs you
signed in; a check-only run runs again as check only.

A run whose Gorunfile reads [tasks from a git repository](gorunfile.md#tasks-from-a-git-repository)
lists them under **Task libraries**: each repository, the ref asked for and the commit it ran.

Adding or editing a task marked `local = true`, or a schedule for one, adds a local server
(`[servers.hosts.localhost]` with `tasks = []`) when the Gorunfile has none, so the task has
somewhere to run. The message after saving says when it did.

A run that a [schedule](schedules.md) started carries a **⏱ scheduled · name** badge, on the
live run while it executes and in History afterwards. Click it to open the Schedules page at that
schedule.

Skipped, missed and failed scheduled runs are listed too, with the reason in the title. A schedule
whose target can't run on a server (for example, a task that isn't `local = true` on a local
server) appears as a failed run.

Tick runs and press **Delete selected** to delete them, or **Delete this run** on a run's own
page. **Delete old runs**, below the list, keeps as many of the newest runs as you ask (10 to start with) and
deletes the rest; both ask first, and a run still going is never deleted. Nothing is trimmed
automatically.

A run that never finished and hasn't sent an event for an hour shows as **stopped reporting**:
its program most likely stopped without finishing it, such as when it was killed or its container
restarted itself mid-run, so the last event never came. Those can be deleted and are trimmed like
finished runs. A task that runs longer than an hour without an event looks the same; it turns
back to running with its next event.

When you know a run's program has stopped, press **Mark stopped** beside it on the History page,
or **Mark as stopped** on its own page, without waiting the hour. It asks first. The run is saved
as failed and shows as **stopped · stale**, with who marked it, when, and when it last reported;
its tasks still shown as running or pending never finished. The assistant is told the same, so it
doesn't read the run as a failure of its own. If the run does finish after all, its real result
replaces the mark. A run this server started and is still going is cancelled instead.

### Config

**Set up → Servers** (`/config`) adds, edits and removes servers and server groups. Tasks,
bundles and schedules are on their own tabs, each with its add form above its list and **Remove**
on each one, saved at once; **Generate tasks** is on Tasks. **Set up → Settings**
(`/config/settings`) has the files, loading, import and export, and NATS. Changes on Servers, and
tasks the model wrote, wait as unsaved changes, shown in a bar with **Save** and **Discard** on
every Set up tab; Tasks lists the unsaved tasks to review. Adding a
server, and a server's Edit form, ask for its **Distribution**: pick one to write it as the
server's `distro`, or leave it on *Detect it* and gorun reads `/etc/os-release` when it needs to
(a run with parts per distribution, Doctor, or the assistant before it writes tasks) and keeps what
it read in the history database, so it outlasts a restart. Load a
Gorunfile by browsing folders on the machine running gorun, or by typing its path. Changes queue
until **Save**, which writes each one into the file it came from and reloads the file. Comments and
layout elsewhere in the file are kept.

**Edit as text**, under the page's title, opens the whole Gorunfile in the editor: the root file,
or any of its local or stored includes, picked from **File** (git includes are left out, as gorun
replaces their checkout). Template completion there reads the vars of the task the cursor is in.
**Save** checks the Gorunfile still loads with the new text first: a file is put back as it was
when it doesn't, a stored Gorunfile is saved as a new version only when it does, and the page
comes back with your text and the error. Save or discard the unsaved changes first,
so neither overwrites the other.

**Export as zip**, next to the list of files, downloads the saved Gorunfile, such as the one kept
in the history database, as a folder that loads as it is:

```
gorunfile/
  Gorunfile            settings, servers, groups and schedules; includes the files below
  tasks/<name>.toml    one task each
  bundles/<name>.toml  one bundle each
```

Local included files are folded in, and so are the tasks and bundles of `stored::` includes, so
the zip loads anywhere. Git includes are kept, with `Gorunfile.lock`, and so are the files kept with
an imported Gorunfile (see Import), so an import exports as it came in. Unsaved changes, comments,
and other files tasks copy or run aren't in the zip.

**Import**, on Set up → Settings and shown when the open Gorunfile is one kept in the history database, replaces it with an
uploaded Gorunfile, a zip holding one and the files it includes, such as an export or a repository
from GitHub's **Code → Download ZIP**, or a checked-out folder: pick the folder and then the
Gorunfile in it. The folder's tasks, includes, scripts and files all come in, but git's files and
`.env` files are never sent. The Gorunfile nearest the top of the zip is the
one used. Local includes are folded into one file. It is checked to load before anything changes.
The Gorunfile before it is kept in the database as an earlier version, and unsaved changes are
dropped. Uploads are limited to 10 MB, and a zip to 50 MB unpacked.

A zip's other files in the Gorunfile's folder and below, such as `cmd_file` scripts and the config
files its commands install, are kept with it in the database. Each gorun on that database writes
them to a folder of their own, `stored/<name>/` in `GORUN_CACHE_DIR`, and the Gorunfile's tasks
run their local commands, checks and verifies there, with `cmd_file` and copy sources resolved
there, as they would beside the file on disk. So a repository like
[mud-setup](https://github.com/jenmud/mud-setup), with tasks in `tasks/*.toml`, scripts in
`tasks/scripts/` and config files in `files/`, imports and runs as it is. `.env` files are never
kept, as they hold secrets: save those on the [Secrets](#secrets) page, or set them in gorun's environment. Neither is `.git/`.
Importing a lone Gorunfile, not a zip, keeps the files already kept, and importing a zip replaces
them.

Editing a task or a bundle on the **Tasks** or **Bundles** page shows its **history** below the
form: each saved version of its Gorunfile that changed it, newest first, marked added, changed or
removed, with the diff of that task or bundle alone. **Restore this version** puts it back as it
was in that version, saved as a new version, so a restore can be undone the same way. A Gorunfile
kept in a file has no saved versions; keep it in git for its history.

**Versions** of a stored Gorunfile, on the **Gorunfiles** page, list every save, newest first, with
how many lines each one added and removed. **Changes** shows the diff from the version before, and
**Compare with current** the diff from any version to the current one. **Make current** switches to
an older version: its text is saved as the newest version, so every version stays and the switch can
be undone the same way. Switching the open Gorunfile reloads it at once. The scripts and files kept
with a Gorunfile are the same for every version; only its text is versioned.

**Generate tasks** (experimental) asks a language model to write tasks from a description, such
as "install postgres and back it up every night". The tasks it writes are checked so they load,
then listed on the Tasks page as unsaved changes: read and fix each one before you save, because the model gets
commands wrong. The model is Qwen3 4B Instruct (Apache 2.0) fine-tuned on gorun, run inside `gorun web` on the GPU
when one is found. A virtual or software GPU counts as one but is slower than the CPU. An admin can keep the built-in model on the CPU with **Run on the CPU only** on the Assistant page, which applies from the next answer and is kept across restarts; `GORUN_LLM_CPU=1` does the same from the environment and can't be switched off on the page. It needs about 5 GB of GPU memory, more with a bigger `GORUN_LLM_CONTEXT`; when there isn't that much free, such as
when another program or another `gorun web` is using it, the model runs on the CPU instead,
which is slower, and the chat says so. The first use downloads llama.cpp (about 36 MB) and the model (2.5 GB) into
`GORUN_LLM_DIR` (default `GORUN_CACHE_DIR/llm`); `gorun pull-model` downloads them ahead, and the
[Docker image with the model](#with-the-assistants-model-built-in) has them built in. Only the web service does this; the command line and the TUI never load a
model. On Linux the built-in model also needs the libffi 8 library; when it is missing, the chat
says so before downloading anything (`apt install libffi8`, `dnf install libffi` or
`apk add libffi`). To use Ollama or another OpenAI-compatible server instead, set `GORUN_LLM_URL` (and
`GORUN_LLM_MODEL` to its model name).

#### Claude

To have Claude answer instead, set `GORUN_LLM_URL` to Anthropic's API and give gorun an API key:

```bash
GORUN_LLM_URL=https://api.anthropic.com GORUN_LLM_API_KEY=sk-ant-... gorun web
```

The key can also come from `ANTHROPIC_API_KEY`. `GORUN_LLM_MODEL` picks the model, by default
`claude-opus-5-5`; `claude-sonnet-5-5` or `claude-haiku-5-5` cost less. gorun speaks Anthropic's
own Messages API: the reply appears as Claude writes it, the prompt and Gorunfile are cached between
turns, and a question Claude declines is answered by the model Anthropic picks for it instead.
Every question sends the
Gorunfile and run output to Anthropic and is billed to that key, and the page says the chat isn't
private. Env vars and template variables are still never sent.

#### Picking the provider on the page

An admin can change who answers without restarting gorun: the Assistant page's **Provider** panel
picks **Built in** (gorun's own model, on this machine), **Claude** (a model name and an Anthropic
API key) or **OpenAI**, or another OpenAI-compatible API such as Ollama or LM Studio (its URL, the
model's name, and a key if it needs one). **Save and switch** switches at once: a chat already
going finishes with the model it started with, and the built-in model is closed to free its
memory.

The choice is kept in the history database, so it lasts across restarts, and it wins over
`GORUN_LLM_URL`, `GORUN_LLM_MODEL` and `GORUN_LLM_API_KEY`; **Use gorun's environment settings**
forgets it. The API key is kept there too, [encrypted](storage.md#the-key-for-saved-secrets), and is
never shown on the page again. Without a history database the choice lasts until gorun stops.

### Assistant

A chat (experimental) with the same language model, set up as a Linux systems administrator. Ask
it about the loaded Gorunfile's tasks and servers, have it summarise runs or explain why a task
failed, or have it write tasks and schedules. It answers only from what it is sent and says when
that doesn't show something, rather than guess; it asks questions first when a request to write
tasks, bundles, schedules or a Gorunfile leaves out what it needs, such as the servers or the
distribution; and it declines questions that aren't about gorun, Linux, servers or deployment.
Each question sends it:

- the Gorunfile's tasks, bundles, schedules and servers, with each server's tasks in run order;
- the tasks and schedules the question names, as TOML, so it can change them;
- for a question about gorun, the two sections of these docs that match it best (from `docs/`,
  built into gorun), so it answers from them rather than from memory; requests, such as for
  tasks, and questions about runs aren't sent any;
- the ten newest runs, leaving out a schedule's missed times (runs of no tasks);
- the newest run in detail, or the one you asked from: how many tasks ended in each state, every
  task's state and how long it took, the slowest ten in order, and, while there is room, each
  task's record as the run kept it: its check and verify commands with their exit codes, its
  command and exit code, and the end of its stdout and stderr. The tasks the question names come
  first, with more of their output, then failed tasks, then the rest; the ones left out for room
  are named, so asking about one by name shows it. A run of more than 40 tasks is counted per
  server instead, and only its tasks that didn't pass are listed.
- the conversation: its newest messages whole, and before them, notes on the rest. Once the
  messages not yet noted pass eight or about 6000 characters, all but the newest question and
  answer become notes: each question as you asked it, so names, versions and ports you gave stay,
  and each answer shortened, its code blocks reduced to the tasks they held. When a chat is still
  too long for the model's context (`GORUN_LLM_CONTEXT`), the oldest exchange is noted down too,
  and it asks again. The notes are made without the model, so they take no time. **Start a new
  conversation** clears them.

The **Model** panel above the chat says where the model stands: not downloaded yet, downloaded
but not loaded, or loaded on the GPU or the CPU, and why it is on the CPU. Once loaded it shows
the model and its size, the GPU and its free memory, the context size, how long loading took,
and how fast the last answer was read and written. It is drawn again after each answer. With
`GORUN_LLM_URL`, it names the server instead, as gorun can't see that server's memory.

The **Models** panel below it lists gorun's own model and every GGUF model in
`GORUN_LLM_DIR/models`, with the one in use. With a [login](#signing-in) only admins can change
it; others see the list.

- **Open** switches to a model and loads it, freeing the one loaded before; **Close** frees the
  model's memory until the next question loads it again. Everyone shares the one model, so these
  are refused while someone is using it: an answer is being written or waiting, or a question
  finished in the last 5 minutes, when their chat may still be going. The refusal offers to
  **Open it anyway** or **Close it anyway**, which still waits for the answer being written. The
  model opened last is used again after a restart, unless `GORUN_LLM_MODEL` names one.
- **Delete** removes a downloaded model, once another one is in use. gorun's own can't be deleted.
- **Search** finds GGUF models on [Hugging Face](https://huggingface.co/models?library=gguf), the
  most downloaded first, with their licences: one that isn't Apache 2.0 or MIT is shown in amber,
  to check before you use it. Open one to list its GGUF files, smallest first, and **Download**
  one. It downloads in the background, one at a time, with its progress shown and a **Cancel**,
  and is checked against the SHA-256 Hugging Face publishes for it before it can be opened.
  Gated models, which need a Hugging Face login, and models split over several files can't be
  downloaded this way.

Any model llama.cpp can run works, but gorun's prompts and training are made for its own model, so
others usually answer worse, and a bigger one needs more memory and is slower. A download doesn't
touch the model in use, so it can run while others ask questions. Without a login, anyone who can
open the web UI can download models onto this machine's disk.

While it answers, the chat shows what it is doing and for how long: downloading the model on first
use (with how far along), loading it, reading the question, then the reply as it is written.
**Stop** ends an answer early. gorun loads the model once and answers one question at a time, whoever asks, so
more people using it never costs more memory, only a wait: the chat says how many questions are
ahead of yours, and with 8 waiting the next is asked to try again in a minute. Each `gorun web`
process loads its own copy, so run one per machine.

Env vars and template variables are never sent. **Ask the assistant** on a run's History page,
or on its card on the Live page, starts the chat on that run instead.

The assistant writes `local = true` on tasks meant for this machine, and on every task when the
Gorunfile has no server that runs over SSH.

It writes small tasks, one step each, chained with `depends_on`, and every one has a `check`
(exits 0 when the step is done, so it is skipped) and a `verify` (fails the task when the step
didn't work). A reply with a task missing either is sent back to the model to fix before it is
offered.

When a reply holds tasks that load, the chat offers **Save these tasks**, which saves them into
the Gorunfile straight away, as an edit on the Tasks page does; there is nothing more to save. A task with unsaved changes is left alone until you save or
discard them. Tasks that don't load are reported, so you can ask it to fix them.

#### Trying the checks before you save

Before a model's tasks are offered, gorun reads every `cmd`, `check` and `verify` with `sh -n`,
which parses a command without running it, and sends one that doesn't parse back to the model to
fix. A command run in the login shell (no `sudo`, no envvars, not `local`) passes when `bash -n`
reads it too.

To go further, pick a server in **Try their checks on**, under the chat and on **Generate tasks**.
gorun then runs only the new tasks' `check` commands there, as `gorun check` does: no copy, `cmd`
or `verify` runs, so nothing changes. A check that exits 127 (a command the server doesn't have),
126, or with a shell syntax error is sent back to the model to fix, as a task that doesn't load
is. If it is still broken after that, the tasks are offered anyway, marked in amber, so you can
fix them by hand. A server that can't be reached, or sudo asking for a password, is reported but
isn't the model's to fix. Trying runs commands on a server, so, like starting a run, it needs a
signed-in user; the picker is disabled otherwise. The trial isn't kept in History.

It writes schedules too: ask "run backup every night at 2am, Sydney time", or "and run it every
Monday" after a request for tasks, and the reply holds a `[[schedule]]` entry. It is checked as
the loader checks one (its target exists, exactly one of `cron` or `at`, a real time zone) and
saved by the same button. Ask it to change a schedule by name, such as "move nightly-backup to
4am", and the reply replaces that schedule in place. Pausing and skipping stay on the
[Schedules](#schedules) page.

It can change tasks too: ask, for example, "add a timeout to the migrate task". When a question
names a task or schedule, the model is sent it as it is now. A task or schedule in the reply with
the name of one the Gorunfile has replaces it, in the file it's defined in, and the chat says
which ones it replaces. Generate tasks only writes new ones. A
task may copy or run a file that isn't there yet; create it before you save, as the Gorunfile
doesn't load without it.

The page says whether the chat is private. It is when the model runs inside gorun, or behind a
`GORUN_LLM_URL` on this machine (`localhost` or a loopback address). With any other URL, each
question sends the Gorunfile and run output to that host, and the page says so in amber.

#### Training data

To help train gorun's model on real questions, an admin can keep the assistant's answers: the
**Training data** link on the Assistant page, **Turn on**, or `GORUN_ASSISTANT_CAPTURE=1` in
gorun's environment. It is off until then, and needs the history database. While it is on, the
Assistant page says so to everyone who uses it, and each answer has 👍 and 👎 to rate it.

For every answer, from the chat and from **Generate tasks**, rated or not, it keeps, in the
history database:

- the whole conversation up to it, every question and reply since the chat started (not only
  the newest ones the model is sent), and the context the model got (the Gorunfile's tasks and
  servers, recent runs, doc sections). Env vars and template variables are never in it;
- the reply, whether its tasks loaded or had to be sent back to fix, and why not;
- when their checks were tried on a server, how each went: done, would run, or broken and why;
- whether someone saved its tasks, and how those tasks ran after: the page counts the runs of
  them that passed and failed since they were saved;
- the rating, and who asked, when there is a [login](#signing-in).

The Training data page lists the newest 100, deletes one or all of them, and **Export JSONL**
downloads them in the shape of `training/data/train.jsonl`: each chat is one line, its
`messages` every question and reply in order, with a `meta` object saying what became of the
answers. `meta.turns` has each reply's rating and outcome (`reply` is its index in `messages`);
`meta.feedback` is the worst rating in the chat, and the run counts are totals. **Clear** on the
Assistant page starts a new chat. An answer asked on its own, from **Generate tasks**, is a line
of its own, and `?turns=1` gives every reply a line instead. The export replaces IP addresses,
e-mail addresses, private keys and tokens that look like AWS, GitHub, Slack or OpenAI ones, and
leaves out who asked; hostnames and names in your Gorunfile stay, so read it before you share
it. `?redact=0` exports it as kept. Nothing is sent anywhere by gorun. See
[training](../training/README.md#real-questions-from-gorun--serve) for using it.

The model is small: it reads failures well when the output says what went wrong, but its tasks
can hold placeholders, such as paths and passwords, to fill in. It is Qwen3 4B Instruct
fine-tuned on gorun by [`training/`](../training): on Gorunfiles, gorun's docs, writing small
tasks that each have a check and a verify, and diagnosing runs. It is published at
[jenmud/gorun-qwen3-4b-GGUF](https://huggingface.co/jenmud/gorun-qwen3-4b-GGUF). To use the stock
Qwen3 4B Instruct, or any other GGUF file, point `GORUN_LLM_MODEL` at the file or its URL.
`make model` downloads the built-in model ahead of the first question.

## Walkthrough: from nothing to a running schedule

This takes about two minutes and uses the [scheduled jobs recipe](../recipes/05-scheduled-jobs/README.md),
which runs only on this machine.

1. Start the web service with the recipe's Gorunfile:

   ```bash
   gorun web -f recipes/05-scheduled-jobs/Gorunfile
   ```

2. Open http://localhost:8080 and go to **Schedules**. The `heartbeat` schedule shows its next
   minute. Its target, `heartbeat`, is a link: click it to open the task.
3. Go to **History**. A `Recipe 5: scheduled jobs` run appears each minute.
4. On **Schedules**, click **Pause** on `heartbeat`, wait a minute, and check **History** for a
   missed entry. Click **Resume**: a missed entry is listed as skipped, since `heartbeat` uses the
   default `missed = "skip"`.
5. Click **Edit** on `heartbeat` and change the cron to `*/2 * * * *`. Save. The table shows the new
   timing at once, and the file changes too.
6. Click **Add a schedule**. Name it `my first check`, target `report`, and pick a one-off time a few
   minutes from now in another zone. Save. It appears in the table with its UTC time and the zone it
   was written in.

## Walkthrough: add a task and run it

1. Open **Tasks** and expand **Add a task**. Name it `hello-web`, command `echo hello from the web`,
   tick *run only on local servers*, and save. The notice confirms it was written to the file.
2. Open **Run**, tick `localhost`, tick `hello-web`, and start the run. The live dashboard shows it.
3. The run appears in **History**, with the task's output when you open it.

## Why a task might not run

- A scheduled or manual run whose target no server can run fails before it starts. It is listed in
  **History** as failed with the reason, such as *local servers only run tasks marked local = true*.
- A task that isn't in a server's list runs only when named (`gorun run TASK`) or as a schedule's target, and only on
  the servers it suits.
- Runs and live updates need NATS. The header says when it isn't connected, and why.
