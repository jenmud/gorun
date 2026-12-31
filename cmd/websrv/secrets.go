package websrv

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

// savedSecret looks up a saved secret, for the configs runs use.
func (a *app) savedSecret(name string) (string, bool, error) {
	return a.store.Secret(context.Background(), name)
}

// secretsPage lists the saved secrets by name, and the ones the open Gorunfile still needs.
func (a *app) secretsPage(w http.ResponseWriter, r *http.Request) {
	msg, bad := flashFrom(r)
	d := ui.SecretsPageData{Flash: msg, FlashBad: bad, NoStore: a.store == nil}
	if name, err := store.SecretName(r.URL.Query().Get("name")); err == nil {
		d.Name = name
	}
	if a.store == nil {
		a.page(w, r, "Secrets", "secrets", ui.SecretsPage(d))
		return
	}
	d.KeyPath = a.store.SecretKeyPath()
	secrets, err := a.store.Secrets(r.Context())
	if err != nil {
		d.Flash, d.FlashBad = "Couldn't read the secrets: "+err.Error(), true
	}
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	usedBy := map[string][]string{}
	if cfg != nil {
		for _, ref := range cfg.SecretRefs() {
			name := strings.ToUpper(ref.Name)
			usedBy[name] = append(usedBy[name], ref.UsedBy...)
			_, set := os.LookupEnv(ref.Name)
			saved := slices.ContainsFunc(secrets, func(s store.Secret) bool { return s.Name == name })
			listed := slices.ContainsFunc(d.Missing, func(m ui.SecretRow) bool { return m.Name == name })
			if err == nil && !set && !saved && !listed {
				d.Missing = append(d.Missing, ui.SecretRow{Name: name, UsedBy: ref.UsedBy})
			}
		}
	}
	for _, s := range secrets {
		d.Secrets = append(d.Secrets, ui.SecretRow{Name: s.Name, UsedBy: usedBy[s.Name], By: s.UpdatedBy, At: s.UpdatedAt, Readable: s.Readable})
	}
	if d.Unreadable, err = a.store.Unreadable(r.Context()); err != nil {
		slog.ErrorContext(r.Context(), "secrets: find what can't be read", "error", err)
	}
	a.page(w, r, "Secrets", "secrets", ui.SecretsPage(d))
}

// setSecretHandler saves a secret, new or in place of the one with its name.
func (a *app) setSecretHandler(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		redirectWith(w, r, "/secrets", "The history database isn't open.", true)
		return
	}
	name, err := a.store.SetSecret(r.Context(), r.PostFormValue("name"), r.PostFormValue("value"), signedIn(r))
	if err != nil {
		redirectWith(w, r, "/secrets", "Not saved: "+err.Error()+".", true)
		return
	}
	slog.InfoContext(r.Context(), "secret saved", "secret", name, "by", signedIn(r))
	redirectWith(w, r, "/secrets", "Saved "+name+".", false)
}

// deleteSecretHandler removes a secret.
func (a *app) deleteSecretHandler(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		redirectWith(w, r, "/secrets", "The history database isn't open.", true)
		return
	}
	name := strings.ToUpper(r.PostFormValue("name"))
	found, err := a.store.DeleteSecret(r.Context(), name)
	switch {
	case err != nil:
		redirectWith(w, r, "/secrets", "Couldn't delete "+name+": "+err.Error(), true)
	case !found:
		redirectWith(w, r, "/secrets", "There is no secret called "+cmp.Or(name, "that")+".", true)
	default:
		slog.InfoContext(r.Context(), "secret deleted", "secret", name, "by", signedIn(r))
		redirectWith(w, r, "/secrets", "Deleted "+name+".", false)
	}
}
