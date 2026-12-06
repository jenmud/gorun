package websrv

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
)

// sourceFiles are the files of cfg that can be edited as text: the root Gorunfile and its local
// and stored includes. Git checkouts are left out, as gorun replaces them.
func sourceFiles(cfg *gorun.Config) []ui.FileOption {
	return slices.DeleteFunc(fileOptions(cfg), func(f ui.FileOption) bool { return gorun.InGitCache(f.Path) })
}

// sourcePage shows one file of the open Gorunfile in the code editor, the root one by default.
func (a *app) sourcePage(w http.ResponseWriter, r *http.Request) {
	msg, bad := flashFrom(r)
	d, err := a.sourceData(r.URL.Query().Get("file"))
	if err != nil {
		redirectWith(w, r, "/config", err.Error(), true)
		return
	}
	if bad {
		d.Error = msg
	} else {
		d.Notice = msg
	}
	a.page(w, r, "Edit as text", "config", ui.SourcePage(d))
}

// sourceData is the page for file, with its text as saved.
func (a *app) sourceData(file string) (ui.SourcePageData, error) {
	a.mu.Lock()
	cfg, pending := a.cfg, len(a.pending)
	a.mu.Unlock()
	if cfg == nil {
		return ui.SourcePageData{}, errors.New("Load a Gorunfile first.")
	}
	files := sourceFiles(cfg)
	if file == "" {
		file = cfg.Path
	}
	i := slices.IndexFunc(files, func(f ui.FileOption) bool { return f.Path == file })
	if i < 0 {
		return ui.SourcePageData{}, fmt.Errorf("%s isn't a file of this Gorunfile that can be edited here.", file)
	}
	d := ui.SourcePageData{Files: files, File: file, Label: files[i].Label, Pending: pending}
	if name := a.storedNameOf(file); name != "" {
		d.Stored = true
		text, err := a.storedText(name)
		if err != nil {
			return d, err
		}
		d.Text = text
		return d, nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return d, fmt.Errorf("Could not read %s: %w", d.Label, err)
	}
	d.Text = string(data)
	return d, nil
}

// sourceSave saves a file edited as text, once the Gorunfile is checked to load with it. When it
// doesn't, the page comes back with the text as it was posted, so nothing typed is lost.
func (a *app) sourceSave(w http.ResponseWriter, r *http.Request) {
	file := r.PostFormValue("file")
	text := strings.ReplaceAll(r.PostFormValue("text"), "\r\n", "\n")
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	d, err := a.sourceData(file)
	if err != nil {
		redirectWith(w, r, "/config", err.Error(), true)
		return
	}
	fail := func(msg string) {
		d.Text, d.Error = text, msg
		w.WriteHeader(http.StatusUnprocessableEntity)
		a.page(w, r, "Edit as text", "config", ui.SourcePage(d))
	}
	if d.Pending > 0 {
		fail("Save or discard the unsaved changes in Gorunfile → Servers and settings first.")
		return
	}

	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	a.mu.Lock()
	root := a.cfgPath
	a.mu.Unlock()
	if name := a.storedNameOf(file); name != "" {
		err = a.saveStored(map[string]string{name: text}, []string{name})
	} else {
		err = a.saveFileText(root, file, text)
	}
	if err != nil {
		fail("Not saved: " + err.Error())
		return
	}
	if err := a.loadConfig(root); err != nil {
		fail("Saved, but it no longer loads: " + err.Error())
		return
	}
	redirectWith(w, r, "/config/source?file="+url.QueryEscape(file), "Saved "+d.Label+".", false)
}

// saveFileText writes text into file, then checks the Gorunfile at root loads; when it doesn't,
// the file is put back as it was.
func (a *app) saveFileText(root, file, text string) error {
	old, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := replaceFile(file, []byte(text)); err != nil {
		return err
	}
	if err := a.newConfig().LoadFile(root); err != nil {
		if rerr := replaceFile(file, old); rerr != nil {
			return fmt.Errorf("it doesn't load (%w), and putting the old file back failed: %v", err, rerr)
		}
		return fmt.Errorf("it wouldn't load, so the file is as it was: %w", err)
	}
	return nil
}

// replaceFile swaps path for data in one rename, keeping its permissions.
func replaceFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".gorun-edit-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if info, err := os.Stat(path); err == nil {
		_ = os.Chmod(tmp.Name(), info.Mode().Perm())
	}
	return os.Rename(tmp.Name(), path)
}
