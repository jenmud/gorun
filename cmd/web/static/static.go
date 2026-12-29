// Package static serves the web UI's scripts, stylesheet and font, embedded so pages need no CDN.
// They are built from cmd/web/editor with make editor and committed, so building gorun needs no
// Node.
package static

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"net/http"
	"strings"
)

var (
	//go:embed editor.js
	editorJS []byte
	//go:embed datastar.js
	datastarJS []byte
	//go:embed app.css
	appCSS []byte
	//go:embed inter.woff2
	interFont []byte
	//go:embed stats.js
	statsJS []byte
	//go:embed ui.js
	uiJS []byte
	//go:embed timeline.js
	timelineJS []byte
	//go:embed map.js
	mapJS []byte
)

// asset is one embedded file, served at a URL that changes with its content so browsers can keep it.
type asset struct {
	path, contentType string
	body, gz          []byte // gz is nil for a file that doesn't shrink, such as a font
	hash              string
}

func newAsset(path, contentType string, body []byte, compress bool) *asset {
	a := &asset{path: path, contentType: contentType, body: body, hash: hashOf(body)}
	if compress {
		a.gz = gzipped(body)
	}
	return a
}

var (
	editor   = newAsset("/static/editor.js", "text/javascript; charset=utf-8", editorJS, true)
	datastar = newAsset("/static/datastar.js", "text/javascript; charset=utf-8", datastarJS, true)
	css      = newAsset("/static/app.css", "text/css; charset=utf-8", appCSS, true)
	stats    = newAsset("/static/stats.js", "text/javascript; charset=utf-8", statsJS, true)
	ui       = newAsset("/static/ui.js", "text/javascript; charset=utf-8", uiJS, true)
	timeline = newAsset("/static/timeline.js", "text/javascript; charset=utf-8", timelineJS, true)
	mapPage  = newAsset("/static/map.js", "text/javascript; charset=utf-8", mapJS, true)
	font     = newAsset("/static/inter.woff2", "font/woff2", interFont, false)
)

// EditorSrc, DatastarSrc and CSSHref are the URLs pages load the assets from.
func EditorSrc() string   { return editor.src() }
func DatastarSrc() string { return datastar.src() }
func CSSHref() string     { return css.src() }

// UISrc is the URL of the script every page runs.
func UISrc() string { return ui.src() }

// UI serves the script every page runs.
func UI(w http.ResponseWriter, r *http.Request) { ui.serve(w, r) }

// StatsSrc is the URL of the Stats page's charts.
func StatsSrc() string { return stats.src() }

// Stats serves the Stats page's charts.
func Stats(w http.ResponseWriter, r *http.Request) { stats.serve(w, r) }

// TimelineSrc is the URL of History's timeline.
func TimelineSrc() string { return timeline.src() }

// Timeline serves History's timeline.
func Timeline(w http.ResponseWriter, r *http.Request) { timeline.serve(w, r) }

// MapSrc is the URL of the Map page's script.
func MapSrc() string { return mapPage.src() }

// Map serves the Map page's script.
func Map(w http.ResponseWriter, r *http.Request) { mapPage.serve(w, r) }

// Editor, Datastar, CSS and Font serve the assets.
func Editor(w http.ResponseWriter, r *http.Request)   { editor.serve(w, r) }
func Datastar(w http.ResponseWriter, r *http.Request) { datastar.serve(w, r) }
func CSS(w http.ResponseWriter, r *http.Request)      { css.serve(w, r) }

// Font serves Inter. The stylesheet names it without a version, so it is cached for a day.
func Font(w http.ResponseWriter, r *http.Request) { font.serve(w, r) }

func (a *asset) src() string { return a.path + "?v=" + a.hash }

func (a *asset) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", a.contentType)
	h.Set("Vary", "Accept-Encoding")
	if r.URL.Query().Get("v") == a.hash {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "public, max-age=86400")
	}
	body := a.body
	if a.gz != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		body = a.gz
	}
	_, _ = w.Write(body)
}

func hashOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}

func gzipped(b []byte) []byte {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = zw.Write(b)
	_ = zw.Close()
	return buf.Bytes()
}
