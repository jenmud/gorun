package websrv

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

// The setup wizard walks someone new through their first run: add a server, check gorun can
// reach it over SSH, then run a harmless sample task on it and show what it printed. Each step
// saves straight to the open Gorunfile, as the Library and Tasks pages do, so nothing waits
// for Save.

// setupTask is the sample task the wizard adds and runs. It only reads: who the server is, its
// system and how long it has been up.
const setupTask = "hello-gorun"

// setupTaskBody is the sample task as it is written into the Gorunfile.
func setupTaskBody() map[string]any {
	return map[string]any{
		"description": "Sample task from Get started: says hello and shows the server's system and uptime. It changes nothing.",
		"cmd":         "echo \"Hello from $(hostname)\"\nuname -srm\nuptime",
	}
}

// setupURL is the wizard's page for a server, and the run of its sample task when there is one.
func setupURL(server, run string) string {
	q := url.Values{}
	if server != "" {
		q.Set("server", server)
	}
	if run != "" {
		q.Set("run", run)
	}
	if len(q) == 0 {
		return "/setup"
	}
	return "/setup?" + q.Encode()
}

// needsSetup reports whether the Gorunfile has no server gorun reaches over SSH yet, so the Live
// page offers the wizard.
func needsSetup(cfg *gorun.Config) bool {
	if cfg == nil {
		return false
	}
	return !slices.ContainsFunc(cfg.Servers, func(s gorun.Server) bool { return !s.IsLocal() })
}

// setupPage shows the wizard: the server step, and the later steps once a server is picked.
func (a *app) setupPage(w http.ResponseWriter, r *http.Request) {
	msg, bad := flashFrom(r)
	d := a.setupData(r.Context(), r.URL.Query().Get("server"), r.URL.Query().Get("run"))
	d.Flash, d.FlashBad = msg, bad
	d.Form = ui.SetupServerForm{User: localUser(), Key: defaultKey()}
	a.page(w, r, "Get started", "setup", ui.SetupPage(d))
}

// setupData is what the wizard shows for server and the run of its sample task.
func (a *app) setupData(ctx context.Context, server, run string) ui.SetupPageData {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()

	d := ui.SetupPageData{Task: setupTask, NATSOff: a.nc == nil}
	if cfg == nil {
		return d
	}
	d.Loaded = true
	// only servers reached over SSH: a local server runs only tasks marked local, and needs no check
	for _, s := range cfg.Servers {
		if s.IsLocal() {
			continue
		}
		addr := s.Address()
		if s.SSH.User != "" {
			addr = s.SSH.User + "@" + addr
		}
		d.Servers = append(d.Servers, ui.SetupServerOption{Name: s.Name, Address: addr})
		if s.Name == server {
			d.Server, d.Address = s.Name, addr
		}
	}
	if d.Server == "" || run == "" || a.store == nil {
		return d
	}
	if rd, err := a.store.GetRun(ctx, run); err == nil && rd != nil {
		v := &ui.SetupRunView{ID: rd.ID, StartedAt: rd.StartedAt, Finished: rd.Finished, Success: rd.Success, Failed: rd.Failed, Error: rd.ServerErrors[d.Server]}
		if t, err := a.store.GetTask(ctx, rd.ID, d.Server, setupTask); err == nil {
			v.Output, v.Errors, v.Exit = strings.TrimSpace(t.Stdout), strings.TrimSpace(t.Stderr), t.ExitCode
			v.TaskFailed = t.State == store.StateFailed
		}
		d.Run = v
	} else {
		d.Run = &ui.SetupRunView{ID: run, Waiting: true}
	}
	return d
}

// setupServerHandler adds the server the first step's form describes to the open Gorunfile.
func (a *app) setupServerHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/setup", "Could not read the form.", true)
		return
	}
	again := func(msg string) {
		d := a.setupData(r.Context(), "", "")
		d.Flash, d.FlashBad = msg, true
		d.Form = ui.SetupServerForm{
			Name: r.PostFormValue("name"), Address: r.PostFormValue("address"),
			User: r.PostFormValue("user"), Key: r.PostFormValue("key"), Distro: r.PostFormValue("distro"),
		}
		w.WriteHeader(http.StatusUnprocessableEntity)
		a.page(w, r, "Get started", "setup", ui.SetupPage(d))
	}

	address := strings.TrimSpace(r.PostFormValue("address"))
	if address == "" {
		again("Give the server's address: a hostname or IP, with :port when SSH isn't on 22.")
		return
	}
	spec := address
	if name := strings.TrimSpace(r.PostFormValue("name")); name != "" {
		spec = name + "=" + address
	}
	parsed, err := gorun.ParseInitServers(spec)
	if err != nil || len(parsed) != 1 {
		if err == nil {
			err = fmt.Errorf("give one server: a hostname or IP, with :port when SSH isn't on 22")
		}
		again(capitalize(err.Error()) + ".")
		return
	}
	s := parsed[0]
	body := map[string]any{"hostname": s.Host}
	ssh := map[string]any{}
	setIf(ssh, "username", r.PostFormValue("user"))
	setIf(ssh, "identityfile", r.PostFormValue("key"))
	if s.Port != 0 {
		ssh["port"] = s.Port
	}
	// a server without SSH settings is this machine, so one is always written; port 22 is what
	// gorun uses when none is given
	if len(ssh) == 0 {
		ssh["port"] = 22
	}
	body["ssh"] = ssh
	if err := checkDistro(r.PostFormValue("distro")); err != nil {
		again(capitalize(err.Error()) + ".")
		return
	}
	setIf(body, "distro", r.PostFormValue("distro"))

	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	a.mu.Lock()
	cfg, pending := a.cfg, slices.Clone(a.pending)
	a.mu.Unlock()
	if cfg == nil {
		again("Open a Gorunfile first.")
		return
	}
	if present(cfg, pending, kindHost, s.Name) {
		again(fmt.Sprintf("A server called %s is already in the Gorunfile. Pick it below, or give this one another name.", s.Name))
		return
	}
	if msg := pendingConflict(pending, kindHost, s.Name); msg != "" {
		again(msg)
		return
	}
	ch := gorun.Change{Kind: kindHost, Name: s.Name, File: cfg.Path, Body: body}
	if err := a.saveDirect(cfg.Path, []gorun.Change{ch}); err != nil {
		again("Could not save it: " + err.Error())
		return
	}
	redirectWith(w, r, setupURL(s.Name, ""), fmt.Sprintf("Added %s to the Gorunfile. Next, check gorun can reach it.", s.Name), false)
}

// localUser is who gorun runs as, the SSH user ssh itself would try first.
func localUser() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return ""
}

// defaultKey is the first of ssh's usual private keys that exists on this machine, as ~/..., or
// "": gorun offers only the key a server names, or the ones ~/.ssh/config names.
func defaultKey() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	for _, name := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
		if _, err := os.Stat(filepath.Join(home, ".ssh", name)); err == nil {
			return "~/.ssh/" + name
		}
	}
	return ""
}

// capitalize starts msg with a capital letter, for errors shown as a sentence.
func capitalize(msg string) string {
	if msg == "" {
		return msg
	}
	return strings.ToUpper(msg[:1]) + msg[1:]
}

// setupTestHandler runs doctor on the picked server and shows the wizard with what it found.
func (a *app) setupTestHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/setup", "Could not read the form.", true)
		return
	}
	name := r.PostFormValue("server")
	cfg, err := a.resolvedConfig()
	if err != nil {
		redirectWith(w, r, setupURL(name, ""), err.Error(), true)
		return
	}
	i := slices.IndexFunc(cfg.Servers, func(s gorun.Server) bool { return s.Name == name && !s.IsLocal() })
	if i < 0 {
		redirectWith(w, r, "/setup", fmt.Sprintf("There is no server called %s reached over SSH. Add it first.", name), true)
		return
	}
	reports := cfg.Doctor(r.Context(), []gorun.Server{cfg.Servers[i]}, nil)
	a.noteDoctorDistros(r.Context(), reports)
	d := a.setupData(r.Context(), name, "")
	if len(reports) == 1 {
		rep := reports[0]
		v := ui.DoctorReportView{Server: rep.Server, Address: rep.Address, State: "ready", Duration: rep.Duration.Round(time.Millisecond).String()}
		switch {
		case rep.Failed():
			v.State = "failing"
		case rep.Warned():
			v.State = "warnings"
		}
		for _, c := range rep.Checks {
			v.Checks = append(v.Checks, ui.DoctorCheckView{Name: c.Name, Status: string(c.Status), Detail: c.Detail, Fix: c.Fix})
		}
		d.Report = &v
		d.Distro = cfg.Servers[i].Distro
		if o := rep.OS; o.ID != "" || o.Name != "" {
			d.ReadOS, d.ReadID, d.ReadKnown = gorun.DescribeOS(o), o.ID, o.Family != ""
		}
	}
	a.page(w, r, "Get started", "setup", ui.SetupPage(d))
}

// setupDistroHandler keeps the distribution the wizard's check read, or the one picked when it
// couldn't read it, as the server's distro in the Gorunfile.
func (a *app) setupDistroHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/setup", "Could not read the form.", true)
		return
	}
	name, distro := r.PostFormValue("server"), formText(r.PostFormValue("distro"))
	back := setupURL(name, "")
	if distro == "" {
		redirectWith(w, r, back, "Pick the distribution "+name+" runs.", true)
		return
	}
	if err := checkDistro(distro); err != nil {
		redirectWith(w, r, back, capitalize(err.Error())+".", true)
		return
	}

	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	a.mu.Lock()
	cfg, pending := a.cfg, slices.Clone(a.pending)
	a.mu.Unlock()
	if cfg == nil {
		redirectWith(w, r, "/setup", "Open a Gorunfile first.", true)
		return
	}
	if msg := pendingConflict(pending, kindHost, name); msg != "" {
		redirectWith(w, r, back, msg, true)
		return
	}
	body, err := currentBody(cfg, pending, kindHost, name)
	if err != nil {
		redirectWith(w, r, back, err.Error(), true)
		return
	}
	body["distro"] = distro
	file := sourceOf(cfg, pending, kindHost, name)
	changes := []gorun.Change{{Kind: kindHost, Name: name, File: file, Remove: true}, {Kind: kindHost, Name: name, File: file, Body: body}}
	if err := a.saveDirect(file, changes); err != nil {
		redirectWith(w, r, back, "Could not save it: "+err.Error(), true)
		return
	}
	redirectWith(w, r, back, fmt.Sprintf("Saved distro = %q for %s in the Gorunfile.", distro, name), false)
}

// setupRunHandler adds the sample task when the Gorunfile lacks it, runs it on the picked
// server alone, and shows the wizard following the run.
func (a *app) setupRunHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/setup", "Could not read the form.", true)
		return
	}
	name := r.PostFormValue("server")
	back := setupURL(name, "")

	a.saveMu.Lock()
	a.mu.Lock()
	cfg, pending, path := a.cfg, slices.Clone(a.pending), a.cfgPath
	a.mu.Unlock()
	if cfg == nil || path == "" {
		a.saveMu.Unlock()
		redirectWith(w, r, "/setup", "Open a Gorunfile first.", true)
		return
	}
	if !slices.ContainsFunc(cfg.Servers, func(s gorun.Server) bool { return s.Name == name && !s.IsLocal() }) {
		a.saveMu.Unlock()
		redirectWith(w, r, "/setup", fmt.Sprintf("There is no server called %s reached over SSH. Add it first.", name), true)
		return
	}
	if _, ok := cfg.Tasks[setupTask]; !ok {
		if msg := pendingConflict(pending, kindTask, setupTask); msg != "" {
			a.saveMu.Unlock()
			redirectWith(w, r, back, msg, true)
			return
		}
		ch := gorun.Change{Kind: kindTask, Name: setupTask, File: cfg.Path, Body: setupTaskBody()}
		if err := a.saveDirect(cfg.Path, []gorun.Change{ch}); err != nil {
			a.saveMu.Unlock()
			redirectWith(w, r, back, "Could not add the sample task: "+err.Error(), true)
			return
		}
	}
	a.saveMu.Unlock()

	run, servers, err := planRun(a.newConfig(), path, []string{name}, []string{setupTask}, nil)
	if err != nil {
		redirectWith(w, r, back, err.Error(), true)
		return
	}
	run.Origin = webOrigin(r)
	// without NATS nothing carries the run's events to the history, so the service records them
	// itself, as it does for schedules
	if a.nc == nil {
		run.Recorder = a
	}
	id := a.launch(run, "setup", servers)
	redirectWith(w, r, setupURL(name, id), fmt.Sprintf("Started %s on %s.", setupTask, name), false)
}
