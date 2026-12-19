package websrv

import (
	"net/url"
	"strings"
	"testing"
)

// The Servers and settings page is split into tabs: a change made on one comes back to it, and
// the address picks the tab shown. Tasks, bundles and schedules aren't among them: they have
// pages of their own.
func TestConfigTabsComeBackToTheTabUsed(t *testing.T) {
	a, _ := newTestApp(t)

	rec := post(t, a, "/config/remove", url.Values{"kind": {kindHost}, "name": {"local-1"}})
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "tab=servers") {
		t.Errorf("removing a server redirects to %q, want the servers tab", loc)
	}
	rec = post(t, a, "/config/discard", url.Values{"tab": {"nats"}})
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "tab=nats") {
		t.Errorf("discarding from the nats tab redirects to %q", loc)
	}
	rec = post(t, a, "/config/discard", url.Values{"tab": {"tasks"}})
	if loc := rec.Header().Get("Location"); strings.Contains(loc, "tab=") {
		t.Errorf("a tab the page doesn't have is passed on: %q", loc)
	}
	rec = post(t, a, "/config/discard", url.Values{"back": {"/tasks"}})
	if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, "/tasks?") {
		t.Errorf("discarding on the Tasks page redirects to %q", loc)
	}

	body := get(t, a, "/config?tab=nats").Body.String()
	if !strings.Contains(body, `data-config-tab="nats" class="`+"-mb-px shrink-0 whitespace-nowrap border-b-2 border-accent") {
		t.Error("the nats tab is not the one shown")
	}
	if !strings.Contains(body, `data-config-panel="servers" class="space-y-4" hidden`) {
		t.Error("the servers tab is not hidden while nats is shown")
	}
	for _, gone := range []string{`data-config-tab="tasks"`, `data-config-tab="bundles"`, `data-config-tab="schedules"`} {
		if strings.Contains(body, gone) {
			t.Errorf("Config still has %s", gone)
		}
	}
	if strings.Contains(get(t, a, "/config").Body.String(), `data-config-panel="servers" class="space-y-4" hidden`) {
		t.Error("servers is not the first tab shown")
	}
}
