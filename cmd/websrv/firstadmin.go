package websrv

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// firstAdmin makes the user admin with a generated password when nobody is an admin, and returns
// the password, or "" when there is nothing to do. Only its hash is kept and it is never logged:
// the startup message is the one place it shows. Until someone signs in with it and chooses their
// own, every start replaces it, so one nobody wrote down locks nobody out.
func (au *auth) firstAdmin(ctx context.Context) (string, error) {
	if au.st == nil || au.key == nil || au.password != "" || len(au.admins) > 0 || len(au.proxy) > 0 {
		return "", nil
	}
	users, err := au.st.Users(ctx)
	if err != nil {
		return "", err
	}
	waiting := false
	for _, u := range users {
		switch {
		case u.NewPassword && u.Name == adminName:
			waiting = true
		case u.Admin:
			return "", nil
		case u.Name == adminName:
			return "", fmt.Errorf("no user is an admin, and the name %s is taken by a plain user: set GORUN_ADMIN_PASSWORD to sign in as an admin", adminName)
		}
	}
	password := generatePassword()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	if waiting {
		err = au.st.ReplaceGeneratedPassword(ctx, adminName, string(hash))
	} else {
		err = au.st.AddUser(ctx, store.User{Name: adminName, PasswordHash: string(hash), Admin: true, NewPassword: true, CreatedAt: time.Now()})
	}
	if err != nil {
		return "", err
	}
	au.usersChanged()
	slog.InfoContext(ctx, "web sign in: generated a password for the first admin", "user", adminName)
	return password, nil
}

// generatePassword is 80 random bits as four groups of letters and digits, easy to copy by hand.
func generatePassword() string {
	t := strings.ToLower(rand.Text())
	return t[:4] + "-" + t[4:8] + "-" + t[8:12] + "-" + t[12:16]
}

// firstAdminWaiting reports whether the generated password hasn't been used yet, so the sign in
// page says where to find it.
func (au *auth) firstAdminWaiting(ctx context.Context) bool {
	if au == nil || au.st == nil || au.password != "" {
		return false
	}
	u, ok, err := au.st.User(ctx, adminName)
	return err == nil && ok && u.NewPassword
}

// newPasswordPaths are all that someone who must choose a new password can use.
var newPasswordPaths = []string{"/password", "/login", "/logout"}

// needNewPassword sends someone who must choose a new password to the page for it. They may look,
// as anyone may, but change nothing.
func needNewPassword(w http.ResponseWriter, r *http.Request) {
	next := "/"
	if r.Method == http.MethodGet {
		next = r.URL.RequestURI()
	}
	to := "/password?" + url.Values{"next": {next}}.Encode()
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || !opensPage(r) {
		denyWith(w, r, "Choose a new password first.", to, "Choose one")
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// opensPage reports whether the browser is opening a page, not a script fetching part of one.
// Browsers send Sec-Fetch-Mode only over HTTPS and to localhost, so Accept decides.
func opensPage(r *http.Request) bool {
	return strings.HasPrefix(r.Header.Get("Accept"), "text/html")
}

func (a *app) passwordPage(w http.ResponseWriter, r *http.Request) {
	next := localPath(r.URL.Query().Get("next"))
	if !a.auth.user(r).NewPassword {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	a.page(w, r, "Choose a new password", "", ui.PasswordPage(ui.PasswordPageData{Next: next}))
}

// choosePasswordHandler replaces the generated password with one the signed-in user chose, and
// keeps this browser signed in.
func (a *app) choosePasswordHandler(w http.ResponseWriter, r *http.Request) {
	next := localPath(r.PostFormValue("next"))
	me := a.auth.user(r)
	if !me.NewPassword {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	bad := func(msg string) {
		w.WriteHeader(http.StatusBadRequest)
		a.page(w, r, "Choose a new password", "", ui.PasswordPage(ui.PasswordPageData{Next: next, Error: msg}))
	}
	password := r.PostFormValue("password")
	if err := checkPassword(password); err != nil {
		bad(err.Error())
		return
	}
	if password != r.PostFormValue("again") {
		bad("The two passwords don't match.")
		return
	}
	u, ok, err := a.store.User(r.Context(), me.Name)
	if err != nil || !ok {
		bad("Couldn't read your user. Try again.")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil {
		bad("That is the password gorun generated. Choose your own.")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err == nil {
		err = a.store.SetUserPassword(r.Context(), me.Name, string(hash))
	}
	if err != nil {
		bad("Couldn't set the password: " + err.Error())
		return
	}
	slog.InfoContext(r.Context(), "web user chose a password", "user", me.Name)
	a.auth.startSession(w, r, me.Name, string(hash))
	http.Redirect(w, r, next, http.StatusSeeOther)
}
