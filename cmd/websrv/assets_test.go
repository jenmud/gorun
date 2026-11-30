package websrv

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/jenmud/gorun/cmd/web/static"
)

// Pages load their stylesheet, scripts and font from gorun itself, so the web UI works with no
// internet and sends nothing to a CDN.
func TestPagesLoadNothingFromAnotherHost(t *testing.T) {
	a, _ := newStoredApp(t)
	external := regexp.MustCompile(`(?i)(src|href)="(https?:)?//[^"]*"`)
	for _, path := range []string{"/", "/config", "/tasks", "/login", "/gorunfiles"} {
		body := get(t, a, path).Body.String()
		for _, m := range external.FindAllString(body, -1) {
			// links people click, such as GitHub and the docs, are fine; loads aren't
			if strings.HasPrefix(m, "href=") && !strings.Contains(body, "<link "+m) && !strings.Contains(body, `<link rel="stylesheet" `+m) {
				continue
			}
			t.Errorf("%s loads %s from another host", path, m)
		}
		for _, want := range []string{static.CSSHref(), static.DatastarSrc(), static.EditorSrc()} {
			if !strings.Contains(body, want) {
				t.Errorf("%s doesn't load %s", path, want)
			}
		}
	}
	for path, ctype := range map[string]string{
		static.CSSHref(): "text/css", static.DatastarSrc(): "text/javascript", "/static/inter.woff2": "font/woff2",
	} {
		rec := httptest.NewRecorder()
		a.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), ctype) || rec.Body.Len() < 1000 {
			t.Errorf("%s = %d %q, %d bytes", path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
		}
	}
	// the built stylesheet has the classes the templates use, including the theme's accent
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, static.CSSHref(), nil))
	for _, class := range []string{".bg-accent", ".text-zinc-100", ".lg\\:grid-cols-\\[1fr_20rem\\]", "font-family:Inter"} {
		if !strings.Contains(rec.Body.String(), class) {
			t.Errorf("app.css lacks %s", class)
		}
	}
}
