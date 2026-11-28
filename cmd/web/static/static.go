// Package static serves the web UI's bundled scripts. editor.js is built from cmd/web/editor
// with make editor and committed, so building gorun needs no Node.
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

//go:embed editor.js
var editorJS []byte

var (
	editorHash = hashOf(editorJS)
	editorGzip = gzipped(editorJS)
)

// EditorSrc is the editor script's URL, which changes with its content so browsers can keep it.
func EditorSrc() string { return "/static/editor.js?v=" + editorHash }

// Editor serves the editor script, gzipped when the browser takes it.
func Editor(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Vary", "Accept-Encoding")
	if r.URL.Query().Get("v") == editorHash {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	body := editorJS
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		body = editorGzip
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
