package websrv

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
)

// starterForm is the Tasks page's form for a task begun from a catalog entry, with the values and
// distribution in q. It is nil when there is no such entry.
func starterForm(id, family string, q url.Values) *ui.StarterForm {
	e, ok := gorun.CatalogEntryByID(id)
	if !ok {
		return nil
	}
	f := &ui.StarterForm{ID: e.ID, Title: e.Title, Description: e.Description, Family: familyValue(family), Families: familyOptions()}
	for _, p := range e.Params {
		v := paramView(p)
		v.Default = cmp.Or(strings.TrimSpace(q.Get("param."+p.Name)), v.Default)
		if v.Required {
			f.Needed = append(f.Needed, v)
		} else {
			f.Optional = append(f.Optional, v)
		}
	}
	f.Wrote, f.Error = starterText(e, family, q)
	f.Text = f.Wrote
	return f
}

// starterText is the task e writes for family with the values in q, or why it can't. Both are
// empty while a value it needs is still to be typed.
func starterText(e gorun.CatalogEntry, family string, q url.Values) (text, problem string) {
	values := map[string]string{}
	for _, p := range e.Params {
		values[p.Name] = strings.TrimSpace(q.Get("param." + p.Name))
		if values[p.Name] == "" && p.Default == "" {
			return "", ""
		}
	}
	text, err := e.Render(family, values)
	if err != nil {
		return "", err.Error()
	}
	return text, ""
}

// starterHandler answers the Tasks page as its boxes are typed in, with the task they write.
func (a *app) starterHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	e, ok := gorun.CatalogEntryByID(q.Get("start"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "The library has no such entry."})
		return
	}
	text, problem := starterText(e, pageFamily(nil, q.Get("distro")), q)
	writeJSON(w, http.StatusOK, map[string]string{"text": text, "error": problem})
}

// starterAdd saves the tasks a starter began, as they were left in the form, into the chosen
// file. From then on they are tasks like any other. When it can't, the form is shown again.
func (a *app) starterAdd(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/tasks", "Could not read the form.", true)
		return
	}
	family := pageFamily(nil, r.PostFormValue("distro"))
	form := starterForm(r.PostFormValue("start"), family, r.PostForm)
	if form == nil {
		redirectWith(w, r, "/tasks", "The library has no such entry.", true)
		return
	}
	// without JavaScript the text is empty, and the boxes say it all
	form.Text = cmp.Or(strings.ReplaceAll(strings.TrimSpace(r.PostFormValue("tasks")), "\r\n", "\n"), form.Text)
	names, note, err := a.saveTasks(form.Text, r.PostFormValue("file"))
	if err != nil {
		form.Error = cmp.Or(form.Error, err.Error())
		a.renderTasks(w, r, http.StatusUnprocessableEntity, form)
		return
	}
	what := "It is yours to change. Pick it on Run to try it, or list it on a server to do it every time."
	if len(names) > 1 {
		what = "They are yours to change. Pick them on Run to try them, or list them on a server to do them every time."
	}
	redirectWith(w, r, "/tasks", fmt.Sprintf("Added %s. %s", strings.Join(names, ", "), what)+note, false)
}

// saveTasks adds the tasks in text, Gorunfile TOML, to file as written, and returns their names.
func (a *app) saveTasks(text, file string) (names []string, note string, err error) {
	if text == "" {
		return nil, "", errors.New("Fill in the boxes first: they write the task.")
	}
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	a.mu.Lock()
	cfg, pending := a.cfg, slices.Clone(a.pending)
	a.mu.Unlock()
	if cfg == nil {
		return nil, "", errors.New("Load a Gorunfile first.")
	}
	if !slices.Contains(cfg.Files, file) {
		return nil, "", errors.New("Pick the file to save into.")
	}
	changes, err := gorun.TaskChanges(text, file)
	if err != nil {
		return nil, "", err
	}
	for _, ch := range changes {
		if err := validName(kindTask, ch.Name); err != nil {
			return nil, "", err
		}
		if msg := pendingConflict(pending, kindTask, ch.Name); msg != "" {
			return nil, "", errors.New(msg)
		}
		if present(cfg, pending, kindTask, ch.Name) {
			return nil, "", fmt.Errorf("A task named %s exists already. Give this one another name.", ch.Name)
		}
		names = append(names, ch.Name)
	}
	if err := a.saveDirect(file, changes); err != nil {
		return nil, "", err
	}
	note, err = a.addLocalServerIfNeeded(changes)
	if err != nil {
		note = " But " + err.Error()
	}
	return names, note, nil
}
