package websrv

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

// The page saves, lists, points out and deletes secrets, and never shows a value.
func TestSecretsPage(t *testing.T) {
	t.Setenv("GORUN_SECRET_KEY_FILE", "")
	a, path := newTestApp(t)
	t.Cleanup(a.stopScheduler)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("\n[tasks.db]\ncmd = \"true\"\nenvvars = { P = \"$TEST_DB_PASSWORD\", H = \"$HOME\" }\n")
	_ = f.Close()
	if err := a.loadConfig(path); err != nil {
		t.Fatal(err)
	}

	page := get(t, a, "/secrets").Body.String()
	if !strings.Contains(page, "data-missing-secrets") || !strings.Contains(page, "/secrets?name=TEST_DB_PASSWORD#save") || !strings.Contains(page, "used by task db") {
		t.Error("the page doesn't say TEST_DB_PASSWORD is needed")
	}
	if strings.Contains(page, "name=HOME") {
		t.Error("the page asks for HOME, which gorun's environment has")
	}

	const value = "correct horse & battery"
	rec := post(t, a, "/secrets/set", url.Values{"name": {"test_db_password"}, "value": {value}})
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || strings.Contains(loc, "bad=1") || strings.Contains(loc, "horse") {
		t.Fatalf("save = %d %s", rec.Code, loc)
	}
	page = get(t, a, "/secrets").Body.String()
	if !strings.Contains(page, `data-secret="TEST_DB_PASSWORD"`) || strings.Contains(page, "data-missing-secrets") || strings.Contains(page, "horse") {
		t.Errorf("after saving, the page is wrong:\n%s", page)
	}
	if v, ok, err := a.newConfig().Secrets("TEST_DB_PASSWORD"); v != value || !ok || err != nil {
		t.Errorf("a run would get %q, %v, %v", v, ok, err)
	}

	rec = post(t, a, "/secrets/set", url.Values{"name": {"X"}, "value": {"abc"}})
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "bad=1") {
		t.Errorf("a short value = %s, want an error", loc)
	}
	post(t, a, "/secrets/delete", url.Values{"name": {"TEST_DB_PASSWORD"}})
	if _, ok, _ := a.savedSecret("TEST_DB_PASSWORD"); ok {
		t.Error("still saved after deleting it")
	}
}

// Changing secrets needs a signed-in user, also while there is no login.
func TestSecretsNeedASignedInUser(t *testing.T) {
	st := testStore(t)
	form := func(path string, c *http.Cookie) *http.Request {
		r := httptest.NewRequest("POST", path, strings.NewReader(""))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if c != nil {
			r.AddCookie(c)
		}
		return r
	}
	_, open := guarded(t, "", "", st)
	a, h := guarded(t, "admin-password", "", st)
	c := signInCookie(t, a, "admin", "admin-password")
	for _, path := range []string{"/secrets/set", "/secrets/delete"} {
		if got := status(open, form(path, nil)); got != http.StatusSeeOther {
			t.Errorf("with no login, POST %s = %d, want it sent back", path, got)
		}
		if got := status(h, form(path, nil)); got != http.StatusForbidden {
			t.Errorf("signed out, POST %s = %d", path, got)
		}
		if got := status(h, form(path, c)); got != http.StatusOK {
			t.Errorf("signed in, POST %s = %d", path, got)
		}
	}
}
