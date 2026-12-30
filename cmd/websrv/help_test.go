package websrv

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// The Help page's images are served, and every page's ? opens a part of it that exists.
func TestHelpPage(t *testing.T) {
	a, _ := newTestApp(t)
	t.Cleanup(a.stopScheduler)

	help := get(t, a, "/help")
	if help.Code != http.StatusOK {
		t.Fatalf("/help = %d", help.Code)
	}
	page := help.Body.String()
	ids := map[string]bool{}
	for _, m := range regexp.MustCompile(`id="([a-z-]+)"`).FindAllStringSubmatch(page, -1) {
		ids[m[1]] = true
	}

	imgs := regexp.MustCompile(`src="(/static/help/[^"]+)"`).FindAllStringSubmatch(page, -1)
	if len(imgs) < 10 {
		t.Fatalf("%d images on the Help page", len(imgs))
	}
	for _, m := range imgs {
		src := strings.ReplaceAll(m[1], "&amp;", "&")
		rec := get(t, a, src)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/webp" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("%s = %d %v", src, rec.Code, rec.Header())
		}
	}
	if rec := get(t, a, "/static/help/nothing.webp"); rec.Code != http.StatusNotFound {
		t.Errorf("a missing image = %d", rec.Code)
	}

	links := regexp.MustCompile(`href="/help#([a-z-]+)"`)
	for _, path := range []string{"/", "/run", "/tasks", "/tasks?edit=hello", "/bundles", "/schedules", "/history", "/map", "/config", "/config/source", "/assistant", "/catalog", "/doctor", "/lint", "/secrets"} {
		body := get(t, a, path).Body.String()
		found := links.FindAllStringSubmatch(body, -1)
		if len(found) == 0 {
			t.Errorf("%s has no help link", path)
		}
		for _, m := range found {
			if !ids[m[1]] {
				t.Errorf("%s links to /help#%s, which isn't on the Help page", path, m[1])
			}
		}
	}
	// the editor's own ? (in editor.js) opens the editor keys
	if !ids["editor-keys"] {
		t.Error("no editor-keys on the Help page")
	}
}
