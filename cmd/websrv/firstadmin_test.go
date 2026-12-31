package websrv

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jenmud/gorun/internal/store"
)

func firstAdmin(t *testing.T, au *auth) string {
	t.Helper()
	p, err := au.firstAdmin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFirstAdminOnlyWithNoAdmin(t *testing.T) {
	ctx := context.Background()
	withAdmin := testStore(t)
	addUser(t, withAdmin, "alice", "alice-pass", true)
	withUser := testStore(t)
	addUser(t, withUser, "bob", "bob-pass1", false)
	for name, c := range map[string]struct {
		au   *auth
		want bool
	}{
		"nobody":         {newAuth(ctx, "", "", "", testStore(t)), true},
		"only a user":    {newAuth(ctx, "", "", "", withUser), true},
		"an admin":       {newAuth(ctx, "", "", "", withAdmin), false},
		"admin password": {newAuth(ctx, "s3cret", "", "", testStore(t)), false},
		"proxy admins":   {newAuth(ctx, "", "alice", "", testStore(t)), false},
		"proxy users":    {newAuth(ctx, "", "", "*", testStore(t)), false},
		"no database":    {newAuth(ctx, "", "", "", nil), false},
	} {
		if got := firstAdmin(t, c.au) != ""; got != c.want {
			t.Errorf("%s: generated a password = %v, want %v", name, got, c.want)
		}
	}

	taken := testStore(t)
	addUser(t, taken, adminName, "plain-user", false)
	if p, err := newAuth(ctx, "", "", "", taken).firstAdmin(ctx); p != "" || err == nil {
		t.Errorf("a plain user called admin: password %q, error %v; want only an error", p, err)
	}
}

func TestFirstAdminMustChooseAPassword(t *testing.T) {
	st := testStore(t)
	a, _ := guarded(t, "", "", st)
	old := firstAdmin(t, a.auth)
	password := firstAdmin(t, a.auth) // a restart before anyone chose their own
	if old == password || !a.auth.on() {
		t.Fatalf("a restart kept the password, or the login is off (%v)", a.auth.on())
	}
	if _, _, ok := a.auth.signIn(context.Background(), adminName, old); ok {
		t.Error("the password from before the restart still works")
	}
	if u, _, _ := st.User(context.Background(), adminName); strings.Contains(u.PasswordHash, password) {
		t.Error("the password is kept unhashed")
	}
	if body := get(t, a, "/login").Body.String(); !strings.Contains(body, "First time here?") {
		t.Error("the sign in page doesn't say where the password is")
	}

	h := a.guard(a.routes())
	do := func(method, path string, form url.Values, cookie *http.Cookie, accept string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", accept)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	const page = "text/html,application/xhtml+xml"
	rec := do("POST", "/login", url.Values{"name": {adminName}, "password": {password}, "next": {"/users"}}, nil, page)
	if got := rec.Header().Get("Location"); got != "/password?next=%2Fusers" {
		t.Errorf("signing in goes to %q", got)
	}
	cookie := rec.Result().Cookies()[0]

	bob := url.Values{"name": {"bob"}, "password": {"bob-pass1"}}
	for _, c := range []struct{ method, path, accept string }{
		{"GET", "/history", page}, {"GET", "/users", page}, {"GET", "/users", "*/*"},
		{"POST", "/users/add", page}, {"POST", "/users/add", "*/*"}, {"POST", "/run", page}, {"POST", "/users/password", page},
	} {
		rec := do(c.method, c.path, bob, cookie, c.accept)
		to := rec.Header().Get("Location")
		if !strings.HasPrefix(to, "/password") && rec.Code != http.StatusForbidden {
			t.Errorf("%s %s (%s) before choosing a password = %d, to %q", c.method, c.path, c.accept, rec.Code, to)
		}
	}
	if _, ok, _ := st.User(context.Background(), "bob"); ok {
		t.Error("added a user before choosing a password")
	}

	choose := func(p, again string) *httptest.ResponseRecorder {
		return do("POST", "/password", url.Values{"password": {p}, "again": {again}, "next": {"/users"}}, cookie, page)
	}
	for _, bad := range [][2]string{{"short", "short"}, {"my-own-pass", "my-own-pasS"}, {password, password}} {
		if rec := choose(bad[0], bad[1]); rec.Code != http.StatusBadRequest {
			t.Errorf("choosing %q and %q = %d", bad[0], bad[1], rec.Code)
		}
	}
	rec = choose("my-own-pass", "my-own-pass")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/users" {
		t.Fatalf("choosing a password = %d, to %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := do("GET", "/users", nil, rec.Result().Cookies()[0], page); rec.Code != 200 {
		t.Errorf("the Users page after choosing one = %d", rec.Code)
	}
	if p := firstAdmin(t, a.auth); p != "" {
		t.Error("a later start replaced the password they chose")
	}
	if _, _, ok := a.auth.signIn(context.Background(), adminName, "my-own-pass"); !ok {
		t.Error("their own password doesn't sign in")
	}
}

// Everyone else is sent on from the page for replacing a generated password.
func TestPasswordPageIsOnlyForAGeneratedPassword(t *testing.T) {
	st := testStore(t)
	a, _ := guarded(t, "", "", st)
	if err := st.AddUser(context.Background(), store.User{Name: adminName, PasswordHash: "x", Admin: true, NewPassword: true, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if rec := get(t, a, "/password?next=/history"); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/history" {
		t.Errorf("signed out, /password = %d, to %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestStartupMessageShowsTheGeneratedPassword(t *testing.T) {
	msg := message(startupInfo{listen: "[::]:8080", adminPassword: "k7pq-2mxd-w4ra-n6tz"})
	for _, want := range []string{"http://localhost:8080/login", "  name       admin\n", "  password   k7pq-2mxd-w4ra-n6tz\n"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the startup message has no %q:\n%s", want, msg)
		}
	}
	if strings.Contains(message(startupInfo{}), "no admin yet") {
		t.Error("the startup message offers a password when none was generated")
	}
}
