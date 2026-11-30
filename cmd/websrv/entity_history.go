package websrv

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/BurntSushi/toml"
	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
)

// historyTable is the Gorunfile table each kind with a history lives in.
var historyTable = map[string]string{kindTask: "tasks", kindBundle: "bundles"}

// entityText returns the table of the task or bundle called name in a Gorunfile's text, as TOML,
// and its body; both are empty when that version doesn't have it.
func entityText(content, table, name string) (string, map[string]any) {
	var doc map[string]any
	if _, err := toml.Decode(content, &doc); err != nil {
		return "", nil
	}
	items, _ := doc[table].(map[string]any)
	body, _ := items[name].(map[string]any)
	if body == nil {
		return "", nil
	}
	text, err := encodeTOML(map[string]any{table: map[string]any{name: body}})
	if err != nil {
		return "", nil
	}
	return string(text), body
}

// entityHistory returns the stored Gorunfile that defines a task or bundle, and each saved
// version of it that changed that item, newest first, with the diff from the version before.
// It is empty for one defined in a file: only Gorunfiles kept in the database have versions.
func (a *app) entityHistory(ctx context.Context, cfg *gorun.Config, pending []gorun.Change, kind, name string) (string, []ui.EntityChange) {
	table, ok := historyTable[kind]
	if !ok || a.store == nil {
		return "", nil
	}
	stored := a.storedNameOf(sourceOf(cfg, pending, kind, name))
	if stored == "" {
		return "", nil
	}
	list, err := a.store.GorunfileHistory(ctx, stored)
	if err != nil {
		return stored, nil
	}
	var rows []ui.EntityChange
	prev := ""
	for i := len(list) - 1; i >= 0; i-- {
		v := list[i]
		text, _ := entityText(v.Content, table, name)
		if text == prev {
			continue
		}
		row := ui.EntityChange{ID: v.ID, SavedAt: v.SavedAt.Local().Format("2006-01-02 15:04:05"), Diff: toUIDiff(diffLines(prev, text))}
		switch {
		case prev == "":
			row.State = "added"
		case text == "":
			row.State = "removed"
		default:
			row.State = "changed"
		}
		row.Restorable = text != ""
		rows = append(rows, row)
		prev = text
	}
	slices.Reverse(rows)
	if len(rows) > 0 {
		// the newest change is how it is now
		rows[0].Current, rows[0].Restorable = true, false
	}
	return stored, rows
}

// restoreEntity puts a task or bundle back as it was in an earlier version of its Gorunfile. The
// restore is saved as a new version, so it can be undone the same way.
func (a *app) restoreEntity(kind, back string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PostFormValue("name")
		id, _ := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
		editBack := back + "?" + url.Values{"edit": {name}}.Encode()
		fail := func(msg string) { redirectWith(w, r, editBack, msg, true) }

		a.saveMu.Lock()
		defer a.saveMu.Unlock()
		a.mu.Lock()
		cfg, pending := a.cfg, slices.Clone(a.pending)
		a.mu.Unlock()
		if cfg == nil {
			redirectWith(w, r, back, "Load a Gorunfile first.", true)
			return
		}
		if msg := pendingConflict(pending, kind, name); msg != "" {
			fail(msg)
			return
		}
		file := sourceOf(cfg, pending, kind, name)
		stored := a.storedNameOf(file)
		if stored == "" {
			fail("Only Gorunfiles kept in the history database have versions to restore from.")
			return
		}
		list, err := a.store.GorunfileHistory(r.Context(), stored)
		if err != nil {
			fail("Could not read its versions: " + err.Error())
			return
		}
		var body map[string]any
		for _, v := range list {
			if v.ID == id {
				_, body = entityText(v.Content, historyTable[kind], name)
			}
		}
		if body == nil {
			fail(fmt.Sprintf("Version %d has no %s called %s.", id, kindNames[kind], name))
			return
		}
		change := gorun.Change{Kind: kind, Name: name, File: file, Body: body}
		if err := checkChangeIn(cfg, change); err != nil {
			fail(err.Error())
			return
		}
		changes := []gorun.Change{change}
		if present(cfg, pending, kind, name) {
			changes = []gorun.Change{{Kind: kind, Name: name, File: file, Remove: true}, change}
		}
		if err := a.saveDirect(file, changes); err != nil {
			fail(err.Error())
			return
		}
		redirectWith(w, r, editBack, fmt.Sprintf("Restored %s %s as it was in version %d. That is saved as a new version, so it can be undone the same way.", kindNames[kind], name, id), false)
	}
}
