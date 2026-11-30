package websrv

import (
	"strings"
	"testing"
)

// With no user and no admin password there is nobody to sign in as: the sign in page says how to
// set up a login instead of sending the visitor away, and every page links to it.
func TestLoginPageSaysHowToSetUpALogin(t *testing.T) {
	a, _ := newStoredApp(t)
	rec := get(t, a, "/login")
	if rec.Code != 200 {
		t.Fatalf("/login = %d, want the page", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"No login is set up yet", `href="/users"`, "GORUN_ADMIN_PASSWORD"} {
		if !strings.Contains(body, want) {
			t.Errorf("the sign in page lacks %q", want)
		}
	}
	if !strings.Contains(get(t, a, "/config").Body.String(), "Set up login") {
		t.Error("the header doesn't link to setting up a login")
	}
}
