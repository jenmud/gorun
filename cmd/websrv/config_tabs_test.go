package websrv

import (
	"net/url"
	"strings"
	"testing"
)

// The Servers and settings page is split into tabs: a change made on one comes back to it, and
// the address picks the tab shown.
func TestConfigTabsComeBackToTheTabUsed(t *testing.T) {
	a, _ := newTestApp(t)

	rec := post(t, a, "/config/remove", url.Values{"kind": {kindTask}, "name": {"hello"}})
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "tab=tasks") {
		t.Errorf("removing a task redirects to %q, want the tasks tab", loc)
	}
	rec = post(t, a, "/config/discard", url.Values{"tab": {"bundles"}})
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "tab=bundles") {
		t.Errorf("discarding from the bundles tab redirects to %q", loc)
	}
	rec = post(t, a, "/config/discard", url.Values{"tab": {"elsewhere"}})
	if loc := rec.Header().Get("Location"); strings.Contains(loc, "tab=") {
		t.Errorf("an unknown tab is passed on: %q", loc)
	}

	body := get(t, a, "/config?tab=schedules").Body.String()
	if !strings.Contains(body, `data-config-tab="schedules" class="`+"-mb-px shrink-0 whitespace-nowrap border-b-2 border-accent") {
		t.Error("the schedules tab is not the one shown")
	}
	if !strings.Contains(body, `data-config-panel="servers" class="space-y-4" hidden`) {
		t.Error("the servers tab is not hidden while schedules is shown")
	}
	if strings.Contains(get(t, a, "/config").Body.String(), `data-config-panel="servers" class="space-y-4" hidden`) {
		t.Error("servers is not the first tab shown")
	}
}
