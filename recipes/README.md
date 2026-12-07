# Recipes

A set of example Gorunfiles that push gorun to its limits. Each one runs against
the demo docker lab in `recipes/docker-compose.yml`.

Most of them use **checks**: a task's `check` runs first and skips the task when
there is nothing to do, and its `verify` runs after the command and fails the
task when the change didn't take. Run a recipe twice to see it: the second run
marks the finished steps `=` *unchanged*. Use `gorun check` instead of `gorun run` in
any of the commands below for a dry run, or add `--force` to run every task anyway. See
[checks](../docs/gorunfile.md#checks-run-only-when-needed).

## Order

1. `recipes/Gorunfile` - start the docker-compose lab (a hundred SSH servers + NATS) locally with `gorun run -f recipes/Gorunfile`. Its checks make it a no-op when the lab is already up.
2. `01-parallel-basics` - ten independent read-only tasks that finish together. No checks: they always run.
3. `02-dependency-dag` - a diamond DAG: fan out, run in parallel, fan back in, with a `verify` on each step.
4. `03-mega-pipeline` - ~20 tasks across six tiers, bundles and fan-in. A rerun only runs the tests; `make`-style checks rebuild only what is out of date.
5. `04-dev-server` - ~230 tasks across fetch/install/configure/smoke tiers, bundles and fan-in. A rerun leaves about 175 of them unchanged.
6. `large-inventory` - split a large Gorunfile across multiple files with `include`; demonstrates organizing tasks, groups and hosts, with Ansible-style ok/changed checks.
7. `local-run` - Go library example: run tasks on the local machine with `RunLocal`, and read each task's state, check and verify from its events.
8. `05-scheduled-jobs` - schedules on this machine: cron, a one-off time, missed runs, and the Schedules page in `gorun web`. A check keeps the backup to once a day.
9. `06-task-library` - a Gorunfile with no tasks of its own: it includes a shared task library from git, pinned to a commit. Library tasks can have checks too.
10. `07-big-upload` - upload a 1 GB release and a folder of 200 files to three servers, with a progress bar per upload. `check_copies` makes a rerun send nothing that is already there. Run `07-big-upload/make-files.sh` first.

## One-time: allow docker access

Set your sudo password in the environment (never in the Gorunfile):

```sh
export SUDO_PASSWORD='your sudo password'
gorun run setup-user -f recipes/Gorunfile
```

Log out and back in afterwards. If you prefer, run `sudo usermod -aG docker $USER` by hand instead.

## Run everything

From the repository root:

```sh
gorun run -f recipes/Gorunfile       # up
gorun run down -f recipes/Gorunfile  # down
gorun run -f recipes/01-parallel-basics/Gorunfile
gorun run -f recipes/02-dependency-dag/Gorunfile
gorun run -f recipes/03-mega-pipeline/Gorunfile
gorun check -f recipes/03-mega-pipeline/Gorunfile  # dry run: what would change
gorun run -f recipes/04-dev-server/Gorunfile
gorun run -f recipes/large-inventory/Gorunfile
gorun run -f recipes/05-scheduled-jobs/Gorunfile                                     # a plain run; schedules need gorun web
gorun run -f recipes/06-task-library/Gorunfile                                       # tasks fetched from git (needs network once)
recipes/07-big-upload/make-files.sh && gorun run -f recipes/07-big-upload/Gorunfile  # upload progress
```

## Tear down

```sh
gorun run down -f recipes/Gorunfile
```
EOF