package websrv

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
)

// lintPage shows what gorun's linter finds in the open Gorunfile.
func (a *app) lintPage(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()

	d := ui.LintPageData{}
	if cfg != nil {
		d.Loaded, d.Path = true, cfg.Path
		for _, f := range cfg.Lint() {
			d.Findings = append(d.Findings, findingView(f))
			switch f.Severity {
			case gorun.SeverityError:
				d.Errors++
			case gorun.SeverityWarning:
				d.Warnings++
			default:
				d.Notes++
			}
		}
	}
	a.page(w, r, "Lint", "lint", ui.LintPage(d))
}

// findingView is a finding as the pages show it.
func findingView(f gorun.Finding) ui.FindingView {
	v := ui.FindingView{Severity: string(f.Severity), Kind: f.Kind, Name: f.Name, Message: f.Message, Line: f.Line, Href: findingHref(f)}
	for _, name := range f.Tasks {
		v.Tasks = append(v.Tasks, ui.TaskLink{Name: name, Href: findingHref(gorun.Finding{Kind: "task", Name: name})})
	}
	return v
}

// findingHref is the page that edits what a finding is about.
func findingHref(f gorun.Finding) string {
	q := url.QueryEscape(f.Name)
	switch f.Kind {
	case "task":
		return "/tasks?edit=" + q
	case "bundle":
		return "/bundles?edit=" + q
	case "schedule":
		return "/schedules"
	case "server", "group", "file":
		if len(f.Tasks) > 0 {
			return "/tasks"
		}
		return "/config"
	}
	return ""
}

// doctorPage lists the servers to check.
func (a *app) doctorPage(w http.ResponseWriter, r *http.Request) {
	a.renderDoctor(w, r, nil, "")
}

// doctorHandler checks the ticked servers and shows what it found.
func (a *app) doctorHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		a.renderDoctor(w, r, nil, "Could not read the form.")
		return
	}
	names := r.Form["server"]
	if len(names) == 0 {
		a.renderDoctor(w, r, nil, "Tick at least one server.")
		return
	}
	cfg, err := a.resolvedConfig()
	if err != nil {
		a.renderDoctor(w, r, nil, err.Error())
		return
	}
	var servers []gorun.Server
	for _, s := range cfg.Servers {
		if slices.Contains(names, s.Name) {
			servers = append(servers, s)
		}
	}
	reports := cfg.Doctor(r.Context(), servers, nil)
	a.noteDoctorDistros(r.Context(), reports)
	a.renderDoctor(w, r, &reports, "")
}

// resolvedConfig loads the saved Gorunfile again with its paths resolved, as a run does, so a
// check reads the same key files a run would: the editor's copy keeps ~/ and relative paths as
// written.
func (a *app) resolvedConfig() (*gorun.Config, error) {
	a.mu.Lock()
	path := a.cfgPath
	a.mu.Unlock()
	if path == "" {
		return nil, errors.New("Open a Gorunfile first.")
	}
	cfg := a.newConfig()
	if err := cfg.LoadFile(path); err != nil {
		return nil, err
	}
	cfg.ResolvePaths(filepath.Dir(cfg.Path))
	return cfg, nil
}

func (a *app) renderDoctor(w http.ResponseWriter, r *http.Request, reports *[]gorun.DoctorReport, errMsg string) {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()

	d := ui.DoctorPageData{Error: errMsg}
	if cfg != nil {
		d.Loaded, d.Path = true, cfg.Path
		for _, f := range cfg.Lint() {
			if f.Severity != gorun.SeverityInfo {
				d.Findings = append(d.Findings, findingView(f))
			}
		}
		pipes, _ := cfg.ServersPipeline()
		ticked := r.Form["server"]
		for _, s := range cfg.Servers {
			d.Servers = append(d.Servers, ui.DoctorServerView{
				Name: s.Name, Address: s.Address(), Tasks: len(pipes[s.Name].Tasks),
				Checked: len(ticked) == 0 || slices.Contains(ticked, s.Name),
			})
		}
	}
	if reports != nil {
		d.Ran = true
		for _, rep := range *reports {
			state := "ready"
			switch {
			case rep.Failed():
				state = "failing"
			case rep.Warned():
				state = "warnings"
			}
			v := ui.DoctorReportView{Server: rep.Server, Address: rep.Address, State: state, Duration: rep.Duration.Round(time.Millisecond).String()}
			for _, c := range rep.Checks {
				v.Checks = append(v.Checks, ui.DoctorCheckView{Name: c.Name, Status: string(c.Status), Detail: c.Detail, Fix: c.Fix})
			}
			d.Reports = append(d.Reports, v)
		}
	}
	a.page(w, r, "Doctor", "doctor", ui.DoctorPage(d))
}

// familyOptions are the distribution families to pick from.
func familyOptions() []ui.FamilyOption {
	out := []ui.FamilyOption{{Value: "any", Label: "Every distribution: each server runs its own part"}}
	for _, f := range gorun.Families {
		out = append(out, ui.FamilyOption{Value: f, Label: gorun.FamilyLabel(f)})
	}
	return out
}

// catalogViews describes entries for a page, with their tasks for family. values holds what to
// put in each entry's fields, by entry id, such as what a form had before it was sent again.
func catalogViews(entries []gorun.CatalogEntry, family string, picked map[string]bool, values map[string]map[string]string) []ui.CatalogEntryView {
	var out []ui.CatalogEntryView
	for _, e := range entries {
		var labels []string
		for _, f := range e.Families() {
			labels = append(labels, gorun.FamilyLabel(f))
		}
		v := ui.CatalogEntryView{ID: e.ID, Title: e.Title, Description: e.Description, Families: strings.Join(labels, "; "), Picked: picked[e.ID], Values: values[e.ID]}
		for _, p := range e.Params {
			v.Params = append(v.Params, paramView(p))
		}
		if !e.Supports(family) {
			family = e.Families()[0]
		}
		v.Tasks, _ = e.TaskNames(family, e.Examples())
		out = append(out, v)
	}
	return out
}

// paramView is a catalog value's field: its default is filled in, unless it follows the others.
func paramView(p gorun.CatalogParam) ui.ParamView {
	v := ui.ParamView{Name: p.Name, Help: p.Help, Default: p.Default, Hint: p.Default, Required: p.Default == ""}
	switch {
	case v.Required:
		v.Hint = "such as " + p.Example
	case strings.Contains(p.Default, "<<"):
		v.Default, v.Hint = "", "filled in for you"
	}
	return v
}

// catalogPage lists the task catalog, with a form to add each entry to the open Gorunfile.
func (a *app) catalogPage(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()

	d := ui.CatalogPageData{}
	d.Notice, d.Error = notes(r)
	if cfg != nil {
		d.Loaded, d.Path = true, cfg.Path
		d.Files = fileOptions(cfg)
		d.Families = familyOptions()
		family := a.pageFamily(r, cfg)
		d.Family = familyValue(family)
		d.Entries = catalogViews(gorun.CatalogFor(family), family, nil, nil)
	}
	a.page(w, r, "Task library", "catalog", ui.CatalogPage(d))
}

// catalogAdd saves a catalog entry's tasks into the chosen file of the open Gorunfile, as the
// Tasks page's add form does.
func (a *app) catalogAdd(w http.ResponseWriter, r *http.Request) {
	fail := func(msg string) {
		redirectWith(w, r, "/catalog?distro="+url.QueryEscape(r.PostFormValue("distro")), msg, true)
	}
	if err := r.ParseForm(); err != nil {
		fail("Could not read the form.")
		return
	}
	entry, ok := gorun.CatalogEntryByID(r.PostFormValue("entry"))
	if !ok {
		fail("The catalog has no such entry.")
		return
	}
	values := map[string]string{}
	for _, p := range entry.Params {
		values[p.Name] = strings.TrimSpace(r.PostFormValue("param." + p.Name))
	}
	family := pageFamily(nil, r.PostFormValue("distro"))
	text, err := entry.Render(family, values)
	if err != nil {
		fail(err.Error())
		return
	}

	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	a.mu.Lock()
	cfg, pending := a.cfg, slices.Clone(a.pending)
	a.mu.Unlock()
	if cfg == nil {
		fail("Load a Gorunfile first.")
		return
	}
	file := r.PostFormValue("file")
	names, changes, err := taskChanges(cfg, pending, text, file, false)
	if err != nil {
		fail(err.Error())
		return
	}
	for _, ch := range changes {
		if msg := pendingConflict(pending, ch.Kind, ch.Name); msg != "" {
			fail(msg)
			return
		}
	}
	if err := a.saveDirect(file, changes); err != nil {
		fail("Could not save them: " + err.Error())
		return
	}
	written := gorun.FamilyLabel(family)
	if family == "" {
		written = "every distribution: gorun runs each server's own part"
	}
	redirectWith(w, r, "/catalog?distro="+url.QueryEscape(familyValue(family)), fmt.Sprintf("Added %s to %s, written for %s. They run once a server or bundle lists them: add them to a server's tasks in Set up → Servers, or to a bundle.", strings.Join(names, ", "), rel(cfg.Path, file), written), false)
}

// initPage is the guided form for a new Gorunfile.
func (a *app) initPage(w http.ResponseWriter, r *http.Request) {
	msg, bad := flashFrom(r)
	d := ui.InitPageData{Flash: msg, FlashBad: bad, Distro: "any", Families: familyOptions()}
	d.Entries = catalogViews(gorun.Catalog(), "", nil, nil)
	a.page(w, r, "New Gorunfile", "gorunfiles", ui.InitPage(d))
}

// initHandler writes a Gorunfile from the guided form, keeps it under its name and opens it.
func (a *app) initHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/gorunfiles/init", "Could not read the form.", true)
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	again := func(msg string) {
		picked := map[string]bool{}
		values := map[string]map[string]string{}
		for _, id := range r.Form["entry"] {
			picked[id] = true
		}
		for _, e := range gorun.Catalog() {
			values[e.ID] = map[string]string{}
			for _, p := range e.Params {
				values[e.ID][p.Name] = r.PostFormValue("param." + e.ID + "." + p.Name)
			}
		}
		d := ui.InitPageData{
			Flash: msg, FlashBad: true, Name: name, Title: r.PostFormValue("title"), Servers: r.PostFormValue("servers"),
			User: r.PostFormValue("user"), Key: r.PostFormValue("key"), Distro: r.PostFormValue("distro"), Families: familyOptions(),
			Entries: catalogViews(gorun.Catalog(), pageFamily(nil, r.PostFormValue("distro")), picked, values),
		}
		w.WriteHeader(http.StatusUnprocessableEntity)
		a.page(w, r, "New Gorunfile", "gorunfiles", ui.InitPage(d))
	}
	if !storedNamePattern.MatchString(name) {
		again("A Gorunfile's name is letters, digits, - and _, starting with a letter or digit.")
		return
	}
	servers, err := gorun.ParseInitServers(r.PostFormValue("servers"))
	if err != nil {
		again(err.Error())
		return
	}
	spec := gorun.InitSpec{
		Title: r.PostFormValue("title"), User: strings.TrimSpace(r.PostFormValue("user")),
		Key: strings.TrimSpace(r.PostFormValue("key")), Servers: servers, Distro: r.PostFormValue("distro"),
	}
	for _, id := range r.Form["entry"] {
		e := gorun.InitEntry{ID: id, Params: map[string]string{}}
		if entry, ok := gorun.CatalogEntryByID(id); ok {
			for _, p := range entry.Params {
				if v := strings.TrimSpace(r.PostFormValue("param." + id + "." + p.Name)); v != "" {
					e.Params[p.Name] = v
				}
			}
		}
		spec.Entries = append(spec.Entries, e)
	}
	text, err := spec.Gorunfile()
	if err != nil {
		again(err.Error())
		return
	}

	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	if _, ok, err := a.store.Gorunfile(r.Context(), name); err != nil || ok {
		again(fmt.Sprintf("A Gorunfile called %s is kept already.", name))
		return
	}
	if _, err := a.store.SaveGorunfile(r.Context(), name, text, time.Now()); err != nil {
		again("Could not save it: " + err.Error())
		return
	}
	if err := a.loadConfig(gorun.StoredPath(name)); err != nil {
		again("Saved it, but it doesn't open: " + err.Error())
		return
	}
	redirectWith(w, r, "/doctor", fmt.Sprintf("Created and opened %s. Check that the servers are ready, then run it.", name), false)
}

// pageFamily is the family a page shows the catalog for: the one picked, else the one all of
// cfg's servers run, else "" for every distribution.
func pageFamily(cfg *gorun.Config, picked string) string {
	if picked == "any" {
		return ""
	}
	if family, ok := gorun.DistroFamily(picked); ok {
		return family
	}
	if cfg != nil {
		if family, ok := cfg.DistroFamily(); ok {
			return family
		}
	}
	return ""
}

// pageFamily is the family a page writes tasks for: the one picked in its address, else the one
// all of cfg's servers run, as far as gorun has seen, else "" for every distribution.
func (a *app) pageFamily(r *http.Request, cfg *gorun.Config) string {
	seen, _ := a.seenDistros(r.Context(), cfg)
	return pageFamily(seen, r.URL.Query().Get("distro"))
}

// familyValue is a family's value in the pages' distribution pickers.
func familyValue(family string) string {
	return cmp.Or(family, "any")
}
