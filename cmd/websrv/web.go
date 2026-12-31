// Package websrv serves the gorun web UI: the live page of what is running, the run page that
// starts runs, the history of saved runs, and the config editor. Runs and live updates go through NATS, and the page
// updates over server-sent events (SSE) using Datastar.
package websrv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/a-h/templ"
	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/static"
	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/history"
	"github.com/jenmud/gorun/internal/envvars"
	inats "github.com/jenmud/gorun/internal/nats"
	"github.com/jenmud/gorun/internal/natsserver"
	"github.com/jenmud/gorun/internal/store"
	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Metrics for the events the service receives, from NATS or from its own scheduled runs.
var (
	meter = otel.Meter("gorun")

	eventTypes, _ = meter.Int64Counter("gorun.nats.events.by_type",
		metric.WithDescription("Number of events by type"), metric.WithUnit("{event}"))
	eventDuration, _ = meter.Float64Histogram("gorun.nats.event.processing.duration",
		metric.WithDescription("Time taken to apply an event"), metric.WithUnit("s"))
	unmarshalErrors, _ = meter.Int64Counter("gorun.nats.message.unmarshal.errors",
		metric.WithDescription("Number of events that could not be read"), metric.WithUnit("{error}"))
)

// Version is gorun's version, recorded with every run the web server starts.
var Version string

// app holds the state the handlers share. Each piece is guarded by mu.
type app struct {
	saveMu sync.Mutex                // one direct save from a page at a time, so edits can't overwrite each other
	genQ   modelQueue                // one use of the model at a time, in order
	genp   atomic.Pointer[generator] // swapped when an admin picks another provider
	// download is the model being downloaded from Hugging Face, one at a time
	download modelDownload
	store    *store.Store
	nc       *inats.Client
	topic    string
	hub      *hub
	auth     *auth
	notifier notifier      // posts runs to the outbound webhooks
	watchNow chan struct{} // wakes watchLoop; nil until it runs

	// pushSoon is set while a coalesced dashboard push is waiting, so task events and copy
	// progress from many servers at once cost one render per interval, not one per event.
	pushSoon atomic.Bool

	mu      sync.Mutex
	dash    ui.DashboardState
	cfgPath string                        // the saved Gorunfile runs and the editor use
	cfg     *gorun.Config                 // the loaded config, for the editor
	pending []gorun.Change                // unsaved editor changes
	runs    map[string]context.CancelFunc // runs started from this page, by UUID
	sched   *gorun.Scheduler              // fires the loaded Gorunfile's schedules, if any
	watches []*watch                      // the Gorunfiles with bundles to check regularly
	nats    natsState                     // how this service reaches NATS; set once at startup
	// seenOS is the distributions read from servers by gorun doctor or before the assistant
	// wrote tasks, by server name, kept in the history database; seenLoaded is set once it was
	// read from there. probeFailed is when a server last couldn't be read, so it waits a while.
	seenOS      map[string]seenDistro
	seenLoaded  bool
	probeFailed map[string]time.Time
	// probeOS reads a server's distribution; nil leaves servers gorun can't place unread
	probeOS func(context.Context, gorun.Server) (gorun.OS, error)

	// noFile is set when the service has no Gorunfile, given or stored: it then shows only the
	// Live and History pages, for runs started elsewhere.
	noFile bool
	// keepsStored is set when the service started without a Gorunfile and keeps its Gorunfiles in
	// the history database, never as files; see stored.go. bg runs the schedules of those that
	// aren't open, so every one's schedules fire.
	keepsStored bool
	bg          map[string]*gorun.Scheduler
	openStored  atomic.Value // the open stored Gorunfile's name, or ""; read without a.mu
}

// Run starts the web server on GORUN_ADDRESS (default :8080). configPath, when set, is the
// Gorunfile to load. Without one the service uses the Gorunfile kept in the history database,
// or, with live or when the database doesn't open, shows only the Live and History pages. logPath is shown in the startup
// message; empty means logs go to stderr. Run exits with status 1 when it can't listen.
func Run(configPath, logPath string, live bool) {
	if err := run(configPath, logPath, live); err != nil {
		fmt.Fprintf(os.Stderr, "gorun: %v\n", err)
		os.Exit(1)
	}
}

// run is Run without the exit, so deferred cleanup happens before gorun exits.
func run(configPath, logPath string, live bool) error {
	dbPath := history.DefaultPath()
	st, dbErr := openStore(dbPath)
	if st != nil {
		defer func() { _ = st.Close() }()
	}

	// a NATS server is started here when none is running, before anything connects to one
	emb, err := natsserver.Ensure(natsserver.Settings{
		ConfigPath: envvars.Get("GORUN_NATS_SERVER_CONFIG"),
		ProbeURL:   inats.DefaultURL,
		ClientURL:  envvars.Get("GORUN_NATS_CLIENT_URL"),
		Skip:       envvars.Get("GORUN_SKIP_NATS") != "",
	})
	if err != nil {
		log.Printf("gorun web: NATS server not started: %v", err)
	}
	if emb != nil {
		defer emb.Stop()
		if err := os.Setenv("GORUN_NATS_CLIENT_URL", emb.URL); err != nil {
			log.Printf("gorun web: %v", err)
		}
	}

	storedNames, err := pickStored(context.Background(), configPath, st, live)
	if err != nil {
		log.Printf("gorun web: %v", err)
	}
	stored := len(storedNames) > 0
	if stored {
		configPath = gorun.StoredPath(storedNames[0])
	}

	gorun.StartNATS()
	nc, err := inats.NewClient()
	if err != nil {
		log.Printf("gorun web: NATS disabled: %v", err)
	}

	if st != nil {
		n, err := st.EncryptStored(context.Background())
		if n > 0 {
			log.Printf("gorun web: encrypted %d webhook and assistant settings saved before v0.74.0; their key is %s, so back it up", n, st.SecretKeyPath())
		}
		if err != nil {
			log.Printf("gorun web: some webhook or assistant settings are not encrypted yet: %v", err)
		}
	}

	a := &app{
		store: st,
		nc:    nc,
		topic: inats.Topic(),
		hub:   &hub{clients: map[chan string]struct{}{}},
		runs:  map[string]context.CancelFunc{},
		nats:  natsStartState(emb, nc, err, envvars.Get("GORUN_SKIP_NATS") != ""),
		auth:  newAuth(context.Background(), envvars.Get("GORUN_ADMIN_PASSWORD"), envvars.Get("GORUN_ADMINS"), envvars.Get("GORUN_PROXY_USERS"), st),

		probeOS: gorun.ReadServerOS,

		noFile:      configPath == "",
		keepsStored: stored,
	}
	a.refreshExpected(context.Background())
	a.genp.Store(a.newGen(a.startProvider(context.Background())))
	defer func() { a.gen().close() }()
	defer a.download.stop()
	if nc != nil {
		defer nc.Close()
		if _, err := nc.Subscribe(a.topic, a.onEvent); err != nil {
			log.Printf("gorun web: subscribe failed: %v", err)
		} else {
			log.Printf("gorun web: subscribed to %s", a.topic)
		}
	}
	info := startupInfo{nats: a.nats, topic: a.topic, dbPath: dbPath, dbErr: dbErr, logPath: logPath, noFile: a.noFile}
	if configPath != "" {
		info.cfgErr = a.loadConfig(configPath)
		if info.cfgErr != nil {
			log.Printf("gorun web: %v", info.cfgErr)
		} else {
			a.mu.Lock()
			info.cfgPath, info.schedules, info.schedulerOn = a.cfgPath, len(a.cfg.Schedules), a.sched != nil
			a.mu.Unlock()
		}
		if stored {
			info.storedName, info.storedCount = storedNames[0], len(storedNames)
			info.storedVersions, _ = st.GorunfileVersions(context.Background(), storedNames[0])
			a.refreshBackground()
		}
	}

	addr := envvars.Get("GORUN_ADDRESS")
	if addr == "" {
		addr = ":8080"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer a.stopScheduler()
	defer a.stopBackground()
	a.watchNow = make(chan struct{}, 1)
	go a.watchLoop(ctx)

	// requests end with the server: an answer the model is writing stops, rather than holding up
	// the exit until it is finished
	reqCtx, cancelRequests := context.WithCancel(context.Background())
	defer cancelRequests()
	srv := &http.Server{Addr: addr, Handler: a.guard(a.routes()), ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context { return reqCtx }}
	go func() {
		<-ctx.Done()
		stop() // a second ctrl-c quits at once
		fmt.Fprintln(os.Stderr, "gorun: stopping; press ctrl+c again to quit now")
		cancelRequests()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	return listenAndServe(srv, addr, func(bound net.Addr) {
		log.Printf("gorun web listening on %s", bound)
		info.listen = bound.String()
		// only once the port is ours: a start that fails must not replace a password another gorun
		// on this database has shown
		var err error
		if info.adminPassword, err = a.auth.firstAdmin(context.Background()); err != nil {
			log.Printf("gorun web: no admin password generated: %v", err)
		}
		info.login = a.auth.describe()
		startupMessage(os.Stdout, info)
	})
}

// listenAndServe binds addr, calls started with the bound address, then serves until srv shuts
// down. Binding first means the startup message is only printed once the port is really ours.
func listenAndServe(srv *http.Server, addr string, started func(net.Addr)) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	started(ln.Addr())
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// routes maps every page and action to its handler. Without a Gorunfile only the Live and
// History pages exist: the others aren't served at all, so they answer 404.
func (a *app) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.livePage)
	mux.HandleFunc("GET /static/editor.js", static.Editor)
	mux.HandleFunc("GET /static/datastar.js", static.Datastar)
	mux.HandleFunc("GET /static/app.css", static.CSS)
	mux.HandleFunc("GET /static/inter.woff2", static.Font)
	mux.HandleFunc("GET /static/stats.js", static.Stats)
	mux.HandleFunc("GET /static/ui.js", static.UI)
	mux.HandleFunc("GET /static/timeline.js", static.Timeline)
	mux.HandleFunc("GET /static/map.js", static.Map)
	mux.HandleFunc("GET /static/help/{name}", static.Help)
	mux.HandleFunc("GET /help", a.helpPage)
	mux.HandleFunc("POST /hooks/{token}", a.hookHandler)
	mux.HandleFunc("GET /webhooks", a.webhooksPage)
	mux.HandleFunc("POST /webhooks/tokens/add", a.addHookTokenHandler)
	mux.HandleFunc("POST /webhooks/tokens/revoke", a.revokeHookTokenHandler)
	mux.HandleFunc("POST /webhooks/add", a.addWebhookHandler)
	mux.HandleFunc("POST /webhooks/delete", a.deleteWebhookHandler)
	mux.HandleFunc("POST /webhooks/test", a.testWebhookHandler)
	mux.HandleFunc("GET /events", a.events)
	mux.HandleFunc("GET /runs/active", a.activeRunsHandler)
	mux.HandleFunc("POST /clear", a.clearFinished)
	mux.HandleFunc("POST /runs/{id}/cancel", a.cancelRun)
	mux.HandleFunc("GET /stats", a.statsPage)
	mux.HandleFunc("GET /stats/data", a.statsDataHandler)
	mux.HandleFunc("GET /history", a.historyPage)
	mux.HandleFunc("GET /history/timeline", a.timelineHandler)
	mux.HandleFunc("GET /history/{id}", a.historyDetail)
	mux.HandleFunc("GET /history/{id}/task", a.taskDetail)
	mux.HandleFunc("GET /history/{id}/timing", a.timingHandler)
	mux.HandleFunc("POST /runs/{id}/delete", a.deleteRun)
	mux.HandleFunc("POST /runs/{id}/stop", a.markStopped)
	mux.HandleFunc("POST /runs/truncate", a.truncateRuns)
	mux.HandleFunc("POST /runs/delete", a.deleteRuns)
	mux.HandleFunc("GET /login", a.loginPage)
	mux.HandleFunc("POST /login", a.loginHandler)
	mux.HandleFunc("POST /logout", a.logoutHandler)
	mux.HandleFunc("GET /password", a.passwordPage)
	mux.HandleFunc("POST /password", a.choosePasswordHandler)
	mux.HandleFunc("GET /users", a.usersPage)
	mux.HandleFunc("POST /users/add", a.addUserHandler)
	mux.HandleFunc("POST /users/password", a.setPasswordHandler)
	mux.HandleFunc("POST /users/delete", a.deleteUserHandler)
	mux.HandleFunc("GET /assistant", a.assistantPage)
	mux.HandleFunc("POST /assistant/chat", a.chatHandler)
	mux.HandleFunc("POST /assistant/feedback", a.feedbackHandler)
	mux.HandleFunc("GET /assistant/captures", a.capturesPage)
	mux.HandleFunc("GET /assistant/captures/export", a.captureExportHandler)
	mux.HandleFunc("POST /assistant/captures/toggle", a.captureToggleHandler)
	mux.HandleFunc("POST /assistant/captures/delete", a.captureDeleteHandler)
	mux.HandleFunc("GET /assistant/stats", a.assistantStatsHandler)
	mux.HandleFunc("GET /assistant/models", a.modelsHandler)
	mux.HandleFunc("POST /assistant/provider", a.providerHandler)
	mux.HandleFunc("POST /assistant/cpu", a.cpuHandler)
	mux.HandleFunc("POST /assistant/models/{action}", a.modelActionHandler)
	mux.HandleFunc("GET /assistant/hub/search", a.hubSearchHandler)
	mux.HandleFunc("GET /assistant/hub/files", a.hubFilesHandler)
	mux.HandleFunc("POST /assistant/hub/download", a.hubDownloadHandler)
	withFile := func(pattern string, h http.HandlerFunc) {
		if !a.noFile {
			mux.HandleFunc(pattern, h)
		}
	}
	withFile("POST /assistant/add", a.addTasksHandler)

	// the pages that need a Gorunfile
	withFile("GET /run", a.runPage)
	withFile("GET /run/steps", a.runStepsHandler)
	withFile("POST /run", a.startRunHandler)
	withFile("POST /run/retry", a.retryHandler)
	withFile("GET /map", a.mapPage)
	withFile("GET /map/data", a.mapDataHandler)
	withFile("GET /tasks", a.tasksPage)
	withFile("GET /bundles", a.bundlesPage)
	withFile("GET /schedules", a.schedulesPage)
	withFile("POST /schedules/pause", a.schedulePause)
	withFile("POST /schedules/resume", a.scheduleResume)
	withFile("POST /schedules/skip", a.scheduleSkip)
	withFile("POST /schedules/edit", a.editEntity(kindSchedule, "/schedules"))
	withFile("POST /schedules/add", a.addEntity(kindSchedule, "/schedules"))
	withFile("POST /tasks/add", a.addEntity(kindTask, "/tasks"))
	withFile("GET /tasks/starter", a.starterHandler)
	withFile("POST /tasks/starter", a.starterAdd)
	withFile("POST /tasks/edit", a.editEntity(kindTask, "/tasks"))
	withFile("POST /bundles/add", a.addEntity(kindBundle, "/bundles"))
	withFile("POST /bundles/edit", a.editEntity(kindBundle, "/bundles"))
	withFile("POST /tasks/restore", a.restoreEntity(kindTask, "/tasks"))
	withFile("POST /bundles/restore", a.restoreEntity(kindBundle, "/bundles"))
	withFile("GET /setup", a.setupPage)
	withFile("POST /setup/server", a.setupServerHandler)
	withFile("POST /setup/test", a.setupTestHandler)
	withFile("POST /setup/distro", a.setupDistroHandler)
	withFile("POST /setup/run", a.setupRunHandler)
	withFile("GET /secrets", a.secretsPage)
	withFile("POST /secrets/set", a.setSecretHandler)
	withFile("POST /secrets/delete", a.deleteSecretHandler)
	withFile("GET /lint", a.lintPage)
	withFile("GET /doctor", a.doctorPage)
	withFile("POST /doctor", a.doctorHandler)
	withFile("GET /catalog", a.catalogPage)
	withFile("POST /catalog/add", a.catalogAdd)
	withFile("GET /config", a.configPage)
	withFile("GET /config/settings", a.configPage)
	withFile("POST /tasks/remove", a.removeEntity(kindTask, "/tasks"))
	withFile("POST /bundles/remove", a.removeEntity(kindBundle, "/bundles"))
	withFile("POST /schedules/remove", a.removeEntity(kindSchedule, "/schedules"))
	withFile("GET /config/edit", a.editPage)
	withFile("GET /config/export", a.exportHandler)
	withFile("GET /config/source", a.sourcePage)
	withFile("POST /config/source", a.sourceSave)
	withFile("GET /file", a.viewFile)
	withFile("POST /config/load", a.loadHandler)
	withFile("POST /config/add", a.addHandler)
	withFile("POST /config/edit", a.editHandler)
	withFile("POST /config/remove", a.removeHandler)
	withFile("POST /config/save", a.saveHandler)
	withFile("POST /config/discard", a.discardHandler)
	withFile("POST /config/generate", a.generateHandler)
	withFile("POST /config/import", a.importHandler)
	if a.keepsStored {
		mux.HandleFunc("GET /gorunfiles", a.gorunfilesPage)
		mux.HandleFunc("POST /gorunfiles/new", a.newGorunfile)
		mux.HandleFunc("GET /gorunfiles/init", a.initPage)
		mux.HandleFunc("POST /gorunfiles/init", a.initHandler)
		mux.HandleFunc("POST /gorunfiles/open", a.openGorunfile)
		mux.HandleFunc("POST /gorunfiles/delete", a.deleteGorunfile)
		mux.HandleFunc("GET /gorunfiles/versions", a.versionsPage)
		mux.HandleFunc("POST /gorunfiles/versions/switch", a.switchVersionHandler)
	}
	return mux
}

// renderCtx is the context pages and live updates are drawn with.
func (a *app) renderCtx() context.Context {
	if a.noFile {
		return ui.WithoutGorunfile(context.Background())
	}
	if a.keepsStored {
		return ui.WithStored(context.Background(), a.currentStored())
	}
	return context.Background()
}

// openStore opens the history database at path. On error it returns a nil store, so the UI
// still works without history.
func openStore(path string) (*store.Store, error) {
	if !store.IsURL(path) {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
	}
	st, err := store.Open(path)
	if err != nil {
		log.Printf("gorun web: history disabled: %v", err)
		return nil, err
	}
	log.Printf("gorun web: history at %s", store.Redact(path))
	return st, nil
}

// onEvent applies one run event from NATS to the dashboard and the history, then pushes
// the change to every open page.
func (a *app) onEvent(m *nats.Msg) {
	a.applyEvent(m.Data)
}

// Record saves one run event to the history database and the live dashboard, as the NATS
// handler does for events it receives: the web service is a gorun.Recorder.
func (a *app) Record(event any) {
	data, err := json.Marshal(event)
	if err != nil {
		return
	}
	a.applyEvent(data)
}

var _ gorun.Recorder = (*app)(nil)

// applyEvent applies one run event, as JSON, to the dashboard and the history, then pushes the
// change to every open page. NATS delivers events this way; so do scheduled runs when NATS is
// down, so their history and live view don't depend on NATS.
func (a *app) applyEvent(data []byte) {
	start := time.Now()
	var ev store.Event
	if err := json.Unmarshal(data, &ev); err != nil {
		unmarshalErrors.Add(context.Background(), 1)
		return
	}
	kind := metric.WithAttributes(attribute.String("type", ev.Type))
	eventTypes.Add(context.Background(), 1, kind)
	defer func() { eventDuration.Record(context.Background(), time.Since(start).Seconds(), kind) }()

	a.mu.Lock()
	a.dash.Apply(ev)
	a.mu.Unlock()

	if ev.Type == "copy_progress" {
		a.pushDashboardSoon() // progress isn't kept in the history
		return
	}

	a.store.Apply(context.Background(), &ev)
	a.notify(ev)
	if ev.Type == "process_finished" {
		a.watchFinished(ev)
	}
	switch ev.Type {
	case "process_started":
		a.pushDashboard() // a new run shows at once
	case "process_finished":
		a.refreshExpected(context.Background())
		a.pushDashboard()
	default:
		// a big fleet sends hundreds of task events a second; each push is the whole
		// dashboard, and a browser that applies them all falls seconds behind
		a.pushDashboardSoon()
	}
}

// render turns a templ component into an HTML string for a viewer who may change things, or, when
// locked, one who may not, so a page that isn't signed in gets its buttons disabled.
func (a *app) render(c templ.Component, locked bool) string {
	var buf bytes.Buffer
	if err := c.Render(ui.WithViewer(a.renderCtx(), ui.Viewer{LoginOn: locked}), &buf); err != nil {
		log.Printf("gorun web: render: %v", err)
		return ""
	}
	return buf.String()
}

// pushDashboard sends the current runs to every open page, drawn for whether its viewer may
// change things.
func (a *app) pushDashboard() {
	a.mu.Lock()
	dash := a.liveDash()
	open := a.render(ui.Dashboard(dash), false)
	locked := open
	if a.auth.on() {
		locked = a.render(ui.Dashboard(dash), true)
	}
	a.mu.Unlock()
	a.hub.broadcast(patch("#dashboard", open), patch("#dashboard", locked))
}

// pushInterval is the least time between two coalesced dashboard pushes.
const pushInterval = 250 * time.Millisecond

// pushDashboardSoon pushes the dashboard after pushInterval, unless a push is already waiting.
func (a *app) pushDashboardSoon() {
	if a.pushSoon.Swap(true) {
		return
	}
	time.AfterFunc(pushInterval, func() {
		a.pushSoon.Store(false)
		a.pushDashboard()
	})
}
