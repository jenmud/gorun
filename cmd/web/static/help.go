package static

import (
	"embed"
	"net/http"
	"path"
	"sync"
)

// The Help page's screenshots and clips, animated WebP recorded by docs/screenshots/help.sh.
//
//go:embed help/*.webp
var helpFiles embed.FS

var helpHashes sync.Map // name -> content hash

// HelpSrc is the URL of a Help image, which changes with its content so browsers can keep it.
func HelpSrc(name string) string {
	if h, ok := helpHashes.Load(name); ok {
		return "/static/help/" + name + "?v=" + h.(string)
	}
	b, err := helpFiles.ReadFile("help/" + name)
	if err != nil {
		return "/static/help/" + name
	}
	h := hashOf(b)
	helpHashes.Store(name, h)
	return "/static/help/" + name + "?v=" + h
}

// Help serves a Help image. WebP is already compressed, so it is sent as it is.
func Help(w http.ResponseWriter, r *http.Request) {
	name := path.Base(r.PathValue("name"))
	b, err := helpFiles.ReadFile("help/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/webp")
	if v := r.URL.Query().Get("v"); v != "" && v == hashOf(b) {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	_, _ = w.Write(b)
}
