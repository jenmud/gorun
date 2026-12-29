package main

import (
	"context"
	"errors"
	"os"
)

// These need a real computer. In a web page (cmd/wasm) they say so.

func runWeb(*options, session) {
	fatal(errors.New("the web UI can't start inside a web page; " + installLink() + " to use it"))
}

func pullModel(context.Context) (libs, model string, err error) {
	return "", "", errors.New("the assistant's model can't run inside a web page; " + installLink() + " to use it")
}

// installLink is "install gorun", as a link (OSC 8) to GORUN_INSTALL_URL when the page sets it.
func installLink() string {
	const text = "install gorun"
	url := os.Getenv("GORUN_INSTALL_URL")
	if url == "" {
		return text
	}
	return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}
