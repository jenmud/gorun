package websrv

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

// webhooksPage lists the tokens, their recent calls and the outbound webhooks.
func (a *app) webhooksPage(w http.ResponseWriter, r *http.Request) {
	msg, bad := flashFrom(r)
	a.renderWebhooks(w, r, ui.WebhooksPageData{Flash: msg, FlashBad: bad})
}

// renderWebhooks fills in d's lists and draws the page; d may carry a token or secret made just now.
func (a *app) renderWebhooks(w http.ResponseWriter, r *http.Request, d ui.WebhooksPageData) {
	ctx := r.Context()
	d.NoStore, d.NoFile, d.Stored = a.store == nil, a.noFile, a.keepsStored
	d.Events, d.Formats = notifyEvents, notifyFormats
	d.HookURL = a.baseURL(r) + "/hooks/"
	if a.store == nil {
		a.page(w, r, "Webhooks", "webhooks", ui.WebhooksPage(d))
		return
	}
	a.mu.Lock()
	if cfg := a.cfg; cfg != nil {
		for _, s := range cfg.Servers {
			d.Servers = append(d.Servers, s.Name)
		}
		for name := range cfg.Bundles {
			d.Bundles = append(d.Bundles, name)
		}
		for _, s := range cfg.Schedules {
			d.Schedules = append(d.Schedules, s.Name)
		}
	}
	a.mu.Unlock()
	sort.Strings(d.Bundles)
	if a.keepsStored {
		files, _ := a.store.Gorunfiles(ctx)
		for _, f := range files {
			d.Gorunfiles = append(d.Gorunfiles, f.Name)
		}
		sort.Strings(d.Gorunfiles)
	}

	fail := func(what string, err error) {
		if err != nil && d.Flash == "" {
			d.Flash, d.FlashBad = "Couldn't read the "+what+": "+err.Error(), true
		}
	}
	tokens, err := a.store.HookTokens(ctx)
	fail("tokens", err)
	for _, t := range tokens {
		d.Tokens = append(d.Tokens, ui.HookTokenRow{
			ID: t.ID, Name: t.Name, Prefix: t.Prefix, Gorunfiles: anyOf(t.Gorunfiles), Servers: anyOf(t.Servers),
			Target: describeTarget(parseHookTarget(t.Target)), CreatedBy: t.CreatedBy, Created: t.CreatedAt, LastUsed: t.LastUsedAt,
		})
	}
	calls, err := a.store.HookCalls(ctx, hookCallsShown)
	fail("calls", err)
	for _, c := range calls {
		d.Calls = append(d.Calls, ui.HookCallRow{At: c.CalledAt, Token: c.TokenName, Client: c.Client, Status: c.Status, RunID: c.RunID, Message: c.Message})
	}
	hooks, err := a.store.Webhooks(ctx)
	fail("webhooks", err)
	for _, h := range hooks {
		host := h.URL
		if u, err := url.Parse(h.URL); err == nil {
			host = u.Host
		}
		if h.Unreadable != nil {
			host = "can't be read: " + h.Unreadable.Error()
		}
		d.Hooks = append(d.Hooks, ui.WebhookRow{
			ID: h.ID, Name: h.Name, Host: host, Format: h.Format, Events: strings.Join(h.Events, ", "), Signed: h.Secret != "",
			CreatedBy: h.CreatedBy, Created: h.CreatedAt, LastAt: h.LastAt, LastStatus: h.LastStatus, LastError: h.LastError,
		})
	}
	a.page(w, r, "Webhooks", "webhooks", ui.WebhooksPage(d))
}

// anyOf is a token's list as the page shows it.
func anyOf(list []string) string {
	if len(list) == 0 {
		return "any"
	}
	return strings.Join(list, ", ")
}

// addHookTokenHandler makes a token and shows it once.
func (a *app) addHookTokenHandler(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		redirectWith(w, r, "/webhooks", "The history database isn't open.", true)
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	if !userName.MatchString(name) {
		redirectWith(w, r, "/webhooks", "A name is up to 64 letters, digits, . _ @ and -, starting with a letter or digit.", true)
		return
	}
	var target hookTarget
	val := strings.TrimSpace(r.PostFormValue("target"))
	switch kind := r.PostFormValue("target_kind"); kind {
	case "task":
		target.Tasks = splitList(val)
	case "bundle":
		target.Bundle = strings.TrimPrefix(val, "@")
	case "schedule":
		target.Schedule = val
	}
	if r.PostFormValue("target_kind") != "" && target.empty() {
		redirectWith(w, r, "/webhooks", "Name the tasks, bundle or schedule the token runs.", true)
		return
	}
	gorunfiles := r.PostForm["gorunfile"]
	if !a.keepsStored {
		gorunfiles = nil
	}
	token, hash, prefix := newHookToken()
	t := store.HookToken{
		Name: name, Hash: hash, Prefix: prefix, Gorunfiles: gorunfiles, Servers: splitList(r.PostFormValue("servers")),
		Target: target.String(), CreatedBy: signedIn(r), CreatedAt: time.Now(),
	}
	if _, err := a.store.AddHookToken(r.Context(), t); err != nil {
		redirectWith(w, r, "/webhooks", "Couldn't keep the token: "+err.Error(), true)
		return
	}
	slog.InfoContext(r.Context(), "webhook token added", "token", name, "by", t.CreatedBy)
	a.renderWebhooks(w, r, ui.WebhooksPageData{NewToken: token, NewTokenName: name})
}

// revokeHookTokenHandler deletes a token, so calls with it stop working.
func (a *app) revokeHookTokenHandler(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		redirectWith(w, r, "/webhooks", "The history database isn't open.", true)
		return
	}
	if err := a.store.DeleteHookToken(r.Context(), r.PostFormValue("id")); err != nil {
		redirectWith(w, r, "/webhooks", "Couldn't revoke the token: "+err.Error(), true)
		return
	}
	slog.InfoContext(r.Context(), "webhook token revoked", "id", r.PostFormValue("id"), "by", signedIn(r))
	redirectWith(w, r, "/webhooks", "Revoked the token.", false)
}

// addWebhookHandler adds an outbound webhook, and shows its signing secret once.
func (a *app) addWebhookHandler(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		redirectWith(w, r, "/webhooks", "The history database isn't open.", true)
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	raw := strings.TrimSpace(r.PostFormValue("url"))
	format := r.PostFormValue("format")
	events := slices.DeleteFunc(slices.Clone(r.PostForm["event"]), func(e string) bool { return !slices.Contains(notifyEvents, e) })
	u, err := url.Parse(raw)
	switch {
	case !userName.MatchString(name):
		redirectWith(w, r, "/webhooks", "A name is up to 64 letters, digits, . _ @ and -, starting with a letter or digit.", true)
		return
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		redirectWith(w, r, "/webhooks", "The URL must start with http:// or https://.", true)
		return
	case !slices.Contains(notifyFormats, format):
		redirectWith(w, r, "/webhooks", "Pick JSON, Slack, Discord or Microsoft Teams.", true)
		return
	case retiredTeamsHost(u.Hostname()):
		redirectWith(w, r, "/webhooks", "Microsoft turned off this kind of Teams address in May 2026. In Teams, open Workflows, pick Send webhook alerts to a channel, and use the address it gives you.", true)
		return
	case len(events) == 0:
		redirectWith(w, r, "/webhooks", "Tick at least one of started, finished, failed and changed.", true)
		return
	}
	secret := strings.TrimSpace(r.PostFormValue("secret"))
	if secret == "" {
		b := make([]byte, 24)
		_, _ = rand.Read(b)
		secret = hex.EncodeToString(b)
	}
	h := store.Webhook{
		Name: name, URL: raw, Format: format, Events: events, Secret: secret, BaseURL: a.baseURL(r),
		CreatedBy: signedIn(r), CreatedAt: time.Now(),
	}
	if _, err := a.store.AddWebhook(r.Context(), h); err != nil {
		redirectWith(w, r, "/webhooks", "Couldn't keep the webhook: "+err.Error(), true)
		return
	}
	slog.InfoContext(r.Context(), "webhook added", "webhook", name, "host", u.Host, "by", h.CreatedBy)
	a.renderWebhooks(w, r, ui.WebhooksPageData{NewSecret: secret, NewSecretName: name})
}

// deleteWebhookHandler removes an outbound webhook.
func (a *app) deleteWebhookHandler(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		redirectWith(w, r, "/webhooks", "The history database isn't open.", true)
		return
	}
	if err := a.store.DeleteWebhook(r.Context(), r.PostFormValue("id")); err != nil {
		redirectWith(w, r, "/webhooks", "Couldn't delete the webhook: "+err.Error(), true)
		return
	}
	redirectWith(w, r, "/webhooks", "Deleted the webhook.", false)
}

// testWebhookHandler posts a sample run to one webhook, once, and says how it went.
func (a *app) testWebhookHandler(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		redirectWith(w, r, "/webhooks", "The history database isn't open.", true)
		return
	}
	hooks, err := a.store.Webhooks(r.Context())
	if err != nil {
		redirectWith(w, r, "/webhooks", "Couldn't read the webhooks: "+err.Error(), true)
		return
	}
	i := slices.IndexFunc(hooks, func(h store.Webhook) bool { return h.ID == r.PostFormValue("id") })
	if i < 0 {
		redirectWith(w, r, "/webhooks", "There is no such webhook.", true)
		return
	}
	run := hookRun{Title: "Test from the Webhooks page", Servers: []string{"web-1"}, Trigger: "web", StartedBy: signedIn(r), Finished: true, Success: true, Total: 1, Changed: 1}
	status, err := a.deliver(r.Context(), hooks[i], "test", run, 1)
	if err != nil {
		redirectWith(w, r, "/webhooks", fmt.Sprintf("The test to %s failed: %v", hooks[i].Name, err), true)
		return
	}
	msg := fmt.Sprintf("Sent a test to %s: it answered %d.", hooks[i].Name, status)
	if status == http.StatusAccepted { // Teams' answer, before its workflow has posted anything
		msg += " That means it was taken, not that it was posted, so check that the message arrives."
	}
	redirectWith(w, r, "/webhooks", msg, false)
}
