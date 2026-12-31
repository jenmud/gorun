package websrv

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
)

// page renders body inside the shared layout.
func (a *app) page(w http.ResponseWriter, r *http.Request, title, active string, body templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := ui.Layout(title, active, a.natsStatus(), body).Render(a.pageCtx(r), w); err != nil {
		log.Printf("gorun web: render %s: %v", title, err)
	}
}

// flashFrom reads the message a redirect carried, and whether it reports an error.
func flashFrom(r *http.Request) (string, bool) {
	q := r.URL.Query()
	return q.Get("flash"), q.Get("bad") == "1"
}

// redirectWith sends the browser to to, carrying a message for the page it lands on.
func redirectWith(w http.ResponseWriter, r *http.Request, to, msg string, bad bool) {
	q := url.Values{}
	q.Set("flash", msg)
	if bad {
		q.Set("bad", "1")
	}
	if to == "/config" {
		to = configBack(r)
	}
	sep := "?"
	if strings.Contains(to, "?") {
		sep = "&"
	}
	http.Redirect(w, r, to+sep+q.Encode(), http.StatusSeeOther)
}

// backPages are the pages a change to the Gorunfile can come back to.
var backPages = []string{"/config", "/config/settings", "/tasks", "/bundles", "/schedules"}

// configBack is the page a change to the Gorunfile goes back to: the form's back, else the page
// of the kind it changed, else Servers. A multipart form is read only if the handler parsed it.
func configBack(r *http.Request) string {
	if r.Form == nil {
		_ = r.ParseForm()
	}
	if back := r.Form.Get("back"); slices.Contains(backPages, back) {
		return back
	}
	return cmp.Or(ui.PageForKind(r.Form.Get("kind")), "/config")
}

// livePage shows what is running now and the runs that finished since.
func (a *app) livePage(w http.ResponseWriter, r *http.Request) {
	msg, bad := flashFrom(r)
	a.mu.Lock()
	dash, hint := a.liveDash(), !a.noFile && needsSetup(a.cfg)
	a.mu.Unlock()
	d := ui.LivePageData{Dashboard: dash, Flash: msg, FlashBad: bad, SetupHint: hint}
	a.page(w, r, "Live", "live", ui.LivePage(d))
}

// runPage is the run page: pick servers and tasks or bundles, and start a run.
func (a *app) runPage(w http.ResponseWriter, r *http.Request) {
	msg, bad := flashFrom(r)
	a.mu.Lock()
	cfg, path := a.cfg, a.cfgPath
	a.mu.Unlock()

	d := ui.RunPageData{
		NATSOK:   a.nc != nil,
		Path:     path,
		Flash:    msg,
		FlashBad: bad,
	}
	switch {
	case cfg != nil:
		d.Servers = serverOptions(cfg)
		// only names in the Gorunfile, as they come from the address
		for _, s := range cfg.Servers {
			if slices.Contains(r.URL.Query()["empty"], s.Name) {
				d.NoTasks = append(d.NoTasks, s.Name)
			}
		}
		for i, s := range d.Servers { // the Map links here with a server or a group picked
			d.Servers[i].Selected = slices.Contains(r.URL.Query()["server"], s.Name)
		}
		d.Tasks = taskOptions(cfg)
		d.Bundles = bundleOptions(cfg, r.URL.Query().Get("bundle"))
	case msg == "":
		d.Flash, d.FlashBad = "No Gorunfile loaded. Load one in Set up → Settings to pick servers and tasks.", true
	}
	if d.Flash == "" && !d.NATSOK {
		d.Flash, d.FlashBad = "NATS is not running, so runs can't start from here.", true
	}
	a.page(w, r, "Run", "run", ui.RunPage(d))
}

// serverOptions lists the servers in the loaded file for the picker.
func serverOptions(cfg *gorun.Config) []ui.ServerOption {
	pipes, _ := cfg.ServersPipeline()
	out := make([]ui.ServerOption, 0, len(cfg.Servers))
	for _, s := range cfg.Servers {
		out = append(out, ui.ServerOption{
			Name:    s.Name,
			Address: s.Address(),
			Tags:    strings.Join(s.Tags, ", "),
			Groups:  strings.Join(s.Groups, ", "),
			Local:   s.IsLocal(),
			Tasks:   len(pipes[s.Name].Tasks),
		})
	}
	return out
}

// taskOptions lists the task library in the loaded file for the picker.
func taskOptions(cfg *gorun.Config) []ui.TaskOption {
	names := slices.Sorted(maps.Keys(cfg.Tasks))
	out := make([]ui.TaskOption, 0, len(names))
	for _, n := range names {
		t := cfg.Tasks[n]
		out = append(out, ui.TaskOption{
			Name:        n,
			Description: t.Description,
			Details:     t.Details,
			Rerun:       t.Rerun,
			Local:       t.Local,
		})
	}
	return out
}

// runHow reads how to run: the form's how, or the check and force that scripts and pages opened
// before an upgrade send. A dry run asked for either way must never become a real one.
func runHow(r *http.Request) (force, check bool, err error) {
	how := r.PostFormValue("how")
	force = how == "force" || r.PostFormValue("force") != ""
	check = how == "check" || r.PostFormValue("check") != ""
	if force && check {
		return false, false, errors.New("Force and check only can't be used together.")
	}
	return force, check, nil
}

// startRunHandler starts the ticked servers and tasks in the background. Each run reads the
// Gorunfile on disk, so unsaved editor changes never run.
func (a *app) startRunHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/run", "Could not read the form.", true)
		return
	}
	if a.nc == nil {
		redirectWith(w, r, "/run", "NATS is not running, so runs can't start.", true)
		return
	}
	a.mu.Lock()
	path := a.cfgPath
	a.mu.Unlock()
	if path == "" {
		redirectWith(w, r, "/run", "Load a Gorunfile in Set up → Settings first.", true)
		return
	}
	if id := r.PostFormValue("again"); id != "" {
		a.runAgain(w, r, id, path)
		return
	}
	if id := r.PostFormValue("changes"); id != "" {
		a.runChanges(w, r, id, path)
		return
	}
	cfg, servers, err := planRun(a.newConfig(), path, r.Form["server"], r.Form["task"], r.Form["bundle"])
	if err != nil {
		back := "/run"
		if none := (noTasksError{}); errors.As(err, &none) {
			back += "?" + url.Values{"empty": none.servers}.Encode()
		}
		redirectWith(w, r, back, err.Error(), true)
		return
	}

	cfg.Origin = webOrigin(r)
	if cfg.Force, cfg.CheckOnly, err = runHow(r); err != nil {
		redirectWith(w, r, "/run", err.Error(), true)
		return
	}
	a.launchWeb(w, r, cfg, servers)
}

// launchWeb starts a run and goes to Live, where it is opened.
func (a *app) launchWeb(w http.ResponseWriter, r *http.Request, cfg *gorun.Config, servers []gorun.Server) {
	id := a.launch(cfg, "web", servers)
	redirectWith(w, r, "/?open="+url.QueryEscape(id), startedOn(len(servers)), false)
}

func startedOn(servers int) string {
	if servers == 1 {
		return "Started on 1 server."
	}
	return fmt.Sprintf("Started on %d servers.", servers)
}

// launch starts cfg's run on servers in the background, where the Live page can cancel it, and
// returns its UUID, which starts with prefix.
func (a *app) launch(cfg *gorun.Config, prefix string, servers []gorun.Server) string {
	return a.launchAs(cfg, newRunID(prefix), servers)
}

func newRunID(prefix string) string {
	return fmt.Sprintf("%s-%d-%d", prefix, os.Getpid(), time.Now().UnixNano())
}

// launchAs is launch for a run whose UUID is already known.
func (a *app) launchAs(cfg *gorun.Config, uuid string, servers []gorun.Server) string {
	cfg.GorunUUID = uuid
	a.start(cfg, servers, func(error) {})
	return uuid
}

// start is launch for a run that has its UUID. done is told how it ended.
func (a *app) start(cfg *gorun.Config, servers []gorun.Server, done func(error)) {
	uuid := cfg.GorunUUID
	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	a.runs[uuid] = cancel
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			delete(a.runs, uuid)
			a.mu.Unlock()
			cancel()
		}()
		err := cfg.Run(ctx, servers...)
		if err != nil {
			log.Printf("gorun web: run %s: %v", uuid, err)
			if !errors.Is(err, gorun.ErrTasksFailed) {
				a.retryNotStarted(uuid, err)
			}
		}
		done(err)
	}()
}

// webOrigin is the origin of a run started from the web UI: the browser's address, and the
// signed-in user who started it. The rest (this machine, its user, the Gorunfile) gorun fills in
// when the run starts.
func webOrigin(r *http.Request) gorun.Origin {
	client := r.RemoteAddr
	if host, _, err := net.SplitHostPort(client); err == nil {
		client = host
	}
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		client += " (forwarded for " + fwd + ")"
	}
	return gorun.Origin{Version: Version, Trigger: "web", Client: client, WebUser: signedIn(r)}
}

// planRun loads the saved Gorunfile into cfg and works out what each ticked server runs. Ticked tasks or
// bundles replace each server's own list, as naming them with gorun run does; with neither, each server
// runs its own list. Ticked local tasks run on this machine without a server being ticked, but
// other tasks need a ticked SSH server. It fails when nothing would run.
func planRun(cfg *gorun.Config, path string, names, tasks, bundles []string) (*gorun.Config, []gorun.Server, error) {
	if len(tasks) > 0 && len(bundles) > 0 {
		return nil, nil, errors.New("Pick tasks or bundles, not both.")
	}
	if len(names) == 0 && len(tasks) == 0 && len(bundles) == 0 {
		return nil, nil, errors.New("Tick a server, or a task marked local = true.")
	}
	if err := cfg.LoadFile(path); err != nil {
		return nil, nil, err
	}
	cfg.ResolvePaths(filepath.Dir(cfg.Path))

	selected := tasks
	if len(bundles) > 0 {
		refs := make([]string, len(bundles))
		for i, b := range bundles {
			refs[i] = gorun.BundlePrefix + b
		}
		expanded, err := cfg.ExpandTaskRefs(refs...)
		if err != nil {
			return nil, nil, err
		}
		if len(expanded) == 0 {
			return nil, nil, errors.New("The chosen bundles expand to no tasks.")
		}
		selected = expanded
	}
	if len(selected) > 0 {
		for i := range cfg.Servers {
			cfg.Servers[i].TaskNames = slices.Clone(selected)
		}
		cfg.SelectedTasks = selected
	}

	pipes, err := cfg.ServersPipeline()
	if err != nil {
		return nil, nil, err
	}
	servers := make([]gorun.Server, 0, len(names))
	for _, n := range names {
		s, ok := pipes[n]
		if !ok {
			return nil, nil, fmt.Errorf("Unknown server %q.", n)
		}
		servers = append(servers, s)
	}
	if len(selected) > 0 {
		var err error
		if servers, err = addLocal(cfg, servers, selected); err != nil {
			return nil, nil, err
		}
	}
	if !slices.ContainsFunc(servers, func(s gorun.Server) bool { return len(s.TaskNames) > 0 }) {
		none := noTasksError{}
		for _, s := range servers {
			none.servers = append(none.servers, s.Name)
		}
		return nil, nil, none
	}
	if !slices.ContainsFunc(servers, func(s gorun.Server) bool { return len(s.Tasks) > 0 }) {
		return nil, nil, errors.New("Nothing to run on the ticked servers. Local servers only run tasks marked local = true, and other tasks only run over SSH.")
	}
	return cfg, servers, nil
}

// noTasksError is a run refused because no task was ticked and the ticked servers list none.
type noTasksError struct{ servers []string }

func (e noTasksError) Error() string {
	if len(e.servers) == 1 {
		return e.servers[0] + " has no tasks yet. Tick the tasks to run on it below, or give it tasks of its own."
	}
	return strings.Join(e.servers, ", ") + " have no tasks yet. Tick the tasks to run on them below, or give them tasks of their own."
}

// addLocal adds this machine to servers when selected has local tasks and no ticked server is
// local, and fails when selected has other tasks but no ticked server reaches them over SSH.
func addLocal(cfg *gorun.Config, servers []gorun.Server, selected []string) ([]gorun.Server, error) {
	var local, remote []string
	for _, n := range selected {
		if cfg.Tasks[n].Local {
			local = append(local, n)
		} else {
			remote = append(remote, n)
		}
	}
	sshServer := func(s gorun.Server) bool { return !s.IsLocal() }
	if len(remote) > 0 && !slices.ContainsFunc(cfg.Servers, sshServer) {
		return nil, fmt.Errorf("This Gorunfile has no server that runs over SSH, and these tasks aren't marked Local: %s. To run them on this machine, edit them on the Tasks page and tick Local.", strings.Join(remote, ", "))
	}
	if len(remote) > 0 && !slices.ContainsFunc(servers, sshServer) {
		return nil, fmt.Errorf("Tick a server to run %s on. Only tasks marked local = true run without one.", strings.Join(remote, ", "))
	}
	if skipped := remoteDeps(cfg, local); len(skipped) > 0 {
		return nil, fmt.Errorf("These tasks would be skipped on this machine, as they aren't marked Local: %s (%s depends on them). Edit them on the Tasks page and tick Local.", strings.Join(skipped, ", "), strings.Join(local, ", "))
	}
	if len(local) == 0 || slices.ContainsFunc(servers, gorun.Server.IsLocal) {
		return servers, nil
	}
	s := cfg.LocalServer()
	s.TaskNames = slices.Clone(selected)
	s, err := cfg.ServerPipeline(s)
	if err != nil {
		return nil, err
	}
	return append(servers, s), nil
}

// remoteDeps lists the tasks the local tasks in names depend on, directly or not, that aren't
// local themselves: a local server skips them, so the local tasks would run without them.
func remoteDeps(cfg *gorun.Config, names []string) []string {
	var out []string
	seen := map[string]bool{}
	queue := slices.Clone(names)
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		deps, _ := cfg.ExpandTaskRefs(cfg.Tasks[name].DependsOn...)
		for _, d := range deps {
			if seen[d] {
				continue
			}
			seen[d] = true
			queue = append(queue, d)
			if !cfg.Tasks[d].Local {
				out = append(out, d)
			}
		}
	}
	slices.Sort(out)
	return out
}

// clearFinished removes the finished runs from the dashboard.
func (a *app) clearFinished(w http.ResponseWriter, _ *http.Request) {
	a.mu.Lock()
	a.dash.ClearFinished()
	a.mu.Unlock()
	a.pushDashboard()
	w.WriteHeader(http.StatusNoContent)
}

// cancelRun stops a run this page started. Runs started elsewhere can't be stopped here.
func (a *app) cancelRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a.mu.Lock()
	var cancels []context.CancelFunc
	for _, run := range a.dash.RunsOf(id) {
		if cancel, ok := a.runs[run]; ok {
			cancels = append(cancels, cancel)
		}
	}
	a.mu.Unlock()
	if len(cancels) == 0 {
		redirectWith(w, r, "/", "That run wasn't started from this page, so it can't be stopped here.", true)
		return
	}
	for _, cancel := range cancels {
		cancel()
	}
	redirectWith(w, r, "/", "Stopping the run.", false)
}

// viewFile shows a file a task in the loaded Gorunfile references, as plain text. Only those
// files are served, so the page can't be used to read anything else on the machine.
func (a *app) viewFile(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	if cfg == nil || !referenced(cfg, path) {
		http.Error(w, "No task in the loaded Gorunfile references that file.", http.StatusNotFound)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		http.Error(w, "Could not read the file: "+err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

// referenced reports whether some task in cfg references path.
func referenced(cfg *gorun.Config, path string) bool {
	for _, t := range cfg.Tasks {
		for _, f := range taskFiles(t, filepath.Dir(cfg.Path)) {
			if f.Path == path {
				return true
			}
		}
	}
	return false
}
