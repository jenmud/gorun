# AGENTS.md

## Layout

- The root package `github.com/jenmud/gorun` **is the library**; `cmd/` is a thin CLI/TUI over it.
  `doc.go` documents the library API and is the source of truth for usage examples (`example_test.go`
  is a runnable one).
- Library files, one job each: `config.go` (the `Config` type, load, path resolving, task
  pipelines, `RunLocal`/`RunTask`), `run.go` (`Run`: plan, then one goroutine per server, then
  per task), `exec.go` (running one task, locally or over SSH, and its result), `tasks.go` (the
  `Task` and `Copy` types, commands and templates, validation), `copy.go` (file copies over scp)
  and `copyprogress.go`, `ssh.go` (SSH client and session limits), `groups.go` (bundles, server
  groups, server selection), `include.go`/`gitinclude.go` (includes), `schedules.go`/`scheduler.go`,
  `edit.go` (writing changes back to a Gorunfile), `events.go` (event types, NATS publishing),
  `env.go` (`$VAR` expansion), `secrets.go` (saved secrets, hiding values), `servers.go`, `logging.go`. `history/` is the public package over
  `internal/store` that saves and reads runs for library users.
- Run events have one wire type, `store.Event` in `internal/store/event.go`, used by the history
  store (`Store.Apply`), the web dashboard and the `history` package. A new event field goes
  there and in the event struct in `events.go`.
- The web UI's look is `cmd/web/editor/src/app.css`: component classes (`btn`, `card`, `field`,
  `tag`, `notice`, `tile`, `fold`) used by the templates, over colours set as CSS variables in
  `tailwind.config.cjs`. The light theme turns the zinc scale over, so `text-zinc-100` is dark text
  there: use the scale's classes or `rgb(var(--zinc-800))`, never a hex colour. It follows Apple's
  look: system greys and blue (`accent`), pill buttons, cards with no borders, `glass` for what
  floats. Motion uses `--spring` (moves, presses) and `--glide` (opens, slides), and goes between
  pages through view transitions. A form with `data-confirm` asks before it is sent; use it and
  `gorunAsk`, not the browser's `confirm`. The shared page
  pieces are in `cmd/web/ui/parts.templ`, the menu in `nav.go`, and the pages' script is
  `cmd/web/static/ui.js`. `timeline.js` (History) and `map.js` (Map) draw theirs from JSON. Datastar
  acts on attributes such as `data-on` and `data-show`, so don't use those names for state.
- `cmd/commands.go` is the command line: each subcommand, its help text and options, finding the
  Gorunfile, and the "did you mean" hints; `main.go` dispatches. Exit 2 means a command-line
  mistake.
- `cmd/` Bubble Tea TUI: `theme.go` (colours, key hints, tables, panes and help every screen
  shares), `select.go`/`selectkeys.go`/`selectpanes.go` (picker), `review.go` (its Ready to run?
  question), `tui.go` (live view), `listview.go` (`gorun list` trees), `historyview.go`, `plain.go` (`--plain`, used when stdout is not a
  terminal). `cmd/websrv` is the web server, `cmd/web/ui` the templ components,
  `internal/store` the history (SQLite, Postgres or MySQL, with
  per-database migrations in `internal/store/migrations/`) and the wire event, `internal/nats` the NATS client,
  `internal/envvars` env access.
- `docs/docs.go` (package `docs`) embeds `docs/*.md` and keyword-searches them by heading: the
  assistant sends the best sections with questions about gorun, so a docs change reaches its
  answers without retraining. `docs/faq.md` holds the questions people ask most.
- `catalog/*.toml` is the task library. An entry with `starter = N` is a starter: the few everyday
  tasks offered by **Add a task** and first by `gorun add`. MUD's rule is that people write their own
  tasks, so a starter writes an ordinary task into their Gorunfile and gorun never changes it
  afterwards. Keep them few, basic and free of the assistant. `scripts/starters/test.sh DISTRO...` runs them on
  real servers in containers, and `.github/workflows/starters.yml` does each week.
- `training/` fine-tunes the assistant's model (see its README). Its seeds become conversations in
  `cmd/websrv/dataset_test.go` (build tag `dataset`), through the real prompts, so a change to the
  assistant's prompt or context only reaches a trained model after rebuilding the data and
  training again. Its `.venv/`, `.hf/`, `.llama.cpp/`, `data/` and `out/` are gitignored, not
  vendored.
- `examples/` holds programs built on the library (`servicedeck`, a web app; `rollout`, a CLI). Each
  is its own module with `replace github.com/jenmud/gorun => ../..`, so root `go test ./...` skips
  them; `make examples` vets and builds them (CI runs it). An API change that breaks them must fix
  them too. Keep their `// docs:begin` / `// docs:end` markers: the website shows those regions.

## Commands

```bash
make test                                  # go test -race ./...  (~8s, hermetic)
go test -race -run TestName ./cmd          # one test
go build ./... && go vet ./...             # no golangci config; keep gofmt clean
make build                                 # builds/gorun + builds/gorun-otel-CTI (gitignored)
make vendor                                # go mod tidy && go mod vendor — vendor/ IS committed
make templ-gen                             # regenerate committed cmd/web/ui/*_templ.go
make editor                                # rebuild the committed web editor bundle (needs Node)
make docker                                # web service image with the assistant's model built in (~3 GB)
make docker-slim                           # the default Alpine image, without the model
make web-dev                               # templ watch + go run ./cmd web (GORUN_ADDRESS=:8080 overridable)
make up / make down                        # recipes lab: 100 SSH containers + NATS (docker compose)
go run ./cmd run -f recipes/Gorunfile          # run the lab's own starter recipe
GORUN_SKIP_NATS=1 go run ./cmd run -f cmd/Gorunfile.empty --plain   # smoke test: local echo tasks only
```

Tests need no docker, network or NATS: `ssh_session_test.go` runs an in-process SSH server and other
tests execute tasks locally.

## Gotchas

- `vendor/` is committed. After any dependency change run `make vendor` and commit the result.
- `third_party/ffi` is a patched copy of `github.com/jupiterrider/ffi` (see its `GORUN.md`), used
  through a `replace` in `go.mod`, so gorun starts without libffi. Upgrading ffi means copying the
  new release there and reapplying the patch. The `replace` also means `go install …@version`
  can't build gorun; build from a clone.
- `cmd/web/static/editor.js` is the web UI's code editor (CodeMirror, vim mode, Go template
  completion), bundled from `cmd/web/editor/src` and committed, so building gorun needs no Node.
  After editing `src/`, run `make editor` (npm ci, the `node --test` tests, esbuild) and commit
  the bundle. `suggest.js` (completion and key help), `template.js` and `prefs.js` are also bundled by the
  website's playground from the gorun module, so keep their exports working. Any `<textarea data-editor="toml|shell|text">` becomes an editor; `data-template`
  adds completion, `data-formats` the TOML/YAML/JSON switch.
- Pages load nothing from a CDN: `cmd/web/static/app.css` (Tailwind 3, built from the templates
  and the Go code's class names by `cmd/web/editor/tailwind.config.cjs`), `datastar.js` (vendored
  in `cmd/web/editor/vendor/`) and `inter.woff2` are built by `make editor` too and committed.
  **A Tailwind class the templates didn't use before has no style until you run `make editor`
  and commit `app.css`**; `TestPagesLoadNothingFromAnotherHost` checks no page loads from
  another host.
- `*_templ.go` files are generated and committed — edit the `.templ` file, then `make templ-gen`.
  `templ` must be installed at `$(go env GOPATH)/bin/templ`; it is not a `go.mod` tool.
- `make build-otel` runs `go tool otelc go build ./cmd` (~30s). It builds in the gitignored
  `.otelc-build/` with its own module and does **not** modify `go.mod`/`vendor/`.
- Adding a TOML field to `Config`, `Task`, `Copy`, `Bundle`, `ServerGroup`, `Server` or `SSH` fails
  `TestEmptyGorunfileDocumentsEveryKey` until the key appears in `cmd/Gorunfile.empty`. That file is
  embedded for `gorun init --example` and is also test-executed, so it must load and run as-is. Update
  `docs/reference.md` and `docs/gorunfile.md` too.
- A schema change is a new `internal/store/migrations/<db>/NNNN_what.sql` for **all three**
  databases (a test checks they match); never edit a released one. `TestStoreOnEveryDatabase`
  runs on Postgres and MySQL only when `GORUN_TEST_POSTGRES_URL` / `GORUN_TEST_MYSQL_URL` are set
  (CI sets them), and it drops that database's tables first.
- `.env` in the repo root is autoloaded by `godotenv` from both `cmd` and the root package, so it
  affects `go run ./cmd` and `go test ./...` (`GORUN_DB_PATH`, `GORUN_NATS_CLIENT_URL`, `OTEL_*`).
  It is gitignored — never commit it. Use `GORUN_SKIP_NATS=1` to stop runs dialing NATS.
- `cmd/aaa_env.go` and the OTEL setup in `cmd/main.go`'s `init` rely on Go's per-file init order
  relative to otelc's generated `otelc.init_otelsdk.go` (injected into package `main` at build time,
  never written into `cmd/`). Don't rename them.
- The instrumented build writes startup logs to stdout before `main`; `instrumentedBuild()` and
  `restoreStdout` in `cmd/main.go` exist to keep the TUI clean. `scripts/install.sh` wraps the
  binary for the same reason.
- The root package also builds for WebAssembly (`GOOS=js GOARCH=wasm go build .`, checked in CI), so a
  web page can load and lint Gorunfiles. `publish_js.go` and the
  `!js` tag on `claude.go` and `publish.go` leave out the NATS and Claude clients, which cuts
  the download from 6.7 to 4.1 MB gzipped. Keep large dependencies that loading and linting don't need out of it.
- `go run ./cmd/wasm` builds the whole command for a web page (checked in CI), for the terminal in the
  website's playground. `*_js.go` files hold what differs there: `process_js.go` acts out connections
  and commands, `internal/store/drivers_js.go` keeps history in the page's SQLite, `cmd/check_js.go`
  checks a Gorunfile for the page's editor, and `cmd/services_js.go` leaves out the web UI and the model. The build patches Bubble Tea, x/term and
  cancelreader from `cmd/wasm/patch`: when one of them is updated and this build breaks, fix the patch.
- `cmd/listview_test.go` opens `../recipes/04-dev-server/Gorunfile`; keep that path working.
- Options may come after a command's arguments (`gorun run deploy -v`) because
  `parseInterspersed` (cmd/commands.go) parses again after each one; keep that when touching flag
  handling. A removed flag goes in `removedFlags`, so it points to what replaced it.
- The picker and live view need a TTY: without one `--plain` is forced and the picker can't open, so drive
  the binary from an agent shell with `gorun run` (or `gorun list`, `gorun check`).
- Library code reads env through `internal/envvars.Get`/`Bool`, not `os.Getenv` directly.
- Every event leaves a run through `run.emit` (`run.go`), which replaces secret values by `***`
  (`secrets.go`). Never call `OnEvent`, a recorder or NATS around it, and mask before logging.
  Saved secrets are encrypted by `internal/store/secrets.go`; no page, command or prompt shows one.
- Every token, API key and secret gorun stores is encrypted, or hashed when only a comparison needs it.
  A new one goes through `SetSecretSetting` or `sealingKey` and `seal` (`internal/store/sealed.go`),
  is listed in `allKept` and `ForgetUnreadable`, and never appears in an error or a log. A webhook's
  URL counts: Slack's, Discord's and Teams' hold a token.
- Secrets never go in a Gorunfile: `env.go` expands `$VAR` from saved secrets, then gorun's environment, and feeds values
  over stdin (`envPrelude`) so they survive `sudo` and stay out of logs, events and the process list.
- Releases (`.goreleaser.yaml`, tag `v*`) ship `gorun` (CGO_ENABLED=0, linux/darwin/windows,
  amd64+arm64) and `gorun-otel` (linux/amd64 only, built via `scripts/go-otel.sh`). Keep sqlite on
  `modernc.org/sqlite` so CGO stays off.
- CI (`.github/workflows/go.yml`, on `master` pushes/PRs) runs the otelc build and
  `go test -race -v ./...` — a failing otelc build breaks CI even though `make build-go` passes.
- After TUI changes, regenerate the terminal screenshots with `docs/screenshots/capture.sh`
  (needs tmux, chromium, ImageMagick, python3). Dashboard screenshots are taken by hand.
- The web UI's Help page (`cmd/web/ui/help.templ`, cheat sheets in `help.go`) embeds WebP
  screenshots and clips from `cmd/web/static/help/`. After a change to a page it shows, record
  them again with `PW=<dir with playwright-core> docs/screenshots/help.sh` (needs chromium, node,
  ffmpeg with libwebp, unshare). Each page's `@helpLink("id")` must name a part of the Help
  page; `TestHelpPage` checks it.
- The repo is a colocated jj repo (`.jj/`). Use jj, not git: `jj st`, `jj log`, `jj commit`,
  `jj bookmark set`, `jj git push`. A hook blocks git commands in agent shells.
- Run the web UI on a chosen port with
  `GORUN_SKIP_NATS=1 GORUN_ADDRESS=127.0.0.1:<port> go run ./cmd web`.

## Docs

`docs/tutorial.md` (step by step), `docs/gorunfile.md` (every option), `docs/running.md` (picker,
live view, CI mode, history), `docs/integrations.md` (web UI, OpenTelemetry, NATS, Go library,
completion), `docs/reference.md` (flags/keys/env), `docs/storage.md` (SQLite, Postgres, MySQL), `recipes/README.md` (demo lab).

`videos/` builds the tutorial videos (script, demo Gorunfile, screen capture and voiceover); see
`videos/README.md`. **A change that a video shows or describes must update that video in the same
work**: narration, recording, rebuilt mp4, then the website copy (gorun-website). Re-record `record.sh` after TUI changes, and update the narration when a feature
it describes changes. The video files themselves are not committed: the website repo serves them.

# Agent Instructions: Go Development

This file provides system-level instructions for AI coding agents operating on this Go project. Follow these guidelines for all code generation, refactoring, and testing.

## Project Core Philosophy
* **Keep changes simple and lean:** Do not over-engineer. Avoid adding unrequested abstractions, layers, or external dependencies.
* **Write concise, purposeful documentation:** Comments and docstrings must be short, clear, and direct. Explain *why* something is done, not *what* the code visibly does.

## Coding Standards

### 1. Simplicity & Idiomatic Go
* Prefer clear, flat logic over deeply nested conditions.
* Use early returns and guard clauses to handle errors or edge cases first.
* Stick strictly to standard library patterns unless third-party packages are explicitly requested or already heavily utilized in the module.

### 2. OpenTelemetry (OTEL) Observability
Integrate tracing, metrics, and structured logging using official `go.opentelemetry.io` packages. Keep instrumentation minimal and tightly scoped.

* **Context Propagation:** Always accept and pass a `context.Context` as the first argument in functions executing I/O, database queries, or external requests.
* **Tracing:** Start a span only for major logical boundaries or heavy operations. Always defer the `span.End()` call immediately after creation.
  ```go
  ctx, span := tracer.Start(ctx, "OperationName")
  defer span.End()
  ```
* **Metrics:** Use standard counters and histograms. Prefer registering instruments once at the package or struct initialization level rather than recreating them inside functions.
* **Structured Logging:** Use OTEL-compliant structured logging or `slog` mapped to OTEL trace contexts. Pass key-value attributes instead of formatting variables directly into log messages.
  ```go
  // Good: Structured with context
  slog.InfoContext(ctx, "processed order", "order_id", id, "amount", total)
  // Avoid: Unstructured string formatting
  slog.Info(fmt.Sprintf("processed order %s with amount %d", id, total))
  ```

### 3. Documentation Style
* **Package documentation:** Keep it to a single, concise paragraph at the top of the primary file.
* **Function docstrings:** Format as a short sentence starting with the function name.
  ```go
  // FetchUser retrieves a user profile by ID from the datastore.
  func FetchUser(ctx context.Context, id string) (*User, error) { ... }
  ```
* **Inline comments:** Use only for non-obvious logic or critical workarounds. Limit to a single line. Do not comment on self-explanatory code.

### 4. Error Handling
* Return errors early and wrap them with helpful, brief contextual strings if it aids debugging.
  ```go
  if err != nil {
      span.RecordError(err) // Record to active OTEL span before returning
      return nil, fmt.Errorf("read config: %w", err)
  }
  ```

## Critical CLI Commands

Always use the following standard toolchains for validation before declaring a task complete:

* **Build:** `go build ./...`
* **Test:** `go test -v -race ./...`
* **Format:** `go fmt ./...`
* **Lint / Vet:** `go vet ./...`

## Definition of Done
Before returning code or finishing a task:
1. Ensure all new code matches the existing style and contains trace context awareness.
2. Run format, vet, and test commands to verify no regressions or race conditions exist.
3. Keep public API changes minimal and cleanly documented.
