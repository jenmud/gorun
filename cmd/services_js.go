package main

import (
	"context"
	"errors"
)

// These need a real computer. In a web page (cmd/wasm) they say so.

func runWeb(*options, session) {
	fatal(errors.New("the web UI can't start inside a web page; install gorun to use it"))
}

func pullModel(context.Context) (libs, model string, err error) {
	return "", "", errors.New("the assistant's model can't run inside a web page")
}
