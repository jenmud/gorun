//go:build !js

package main

import (
	"context"
	"os"

	web "github.com/jenmud/gorun/cmd/websrv"
	"github.com/jenmud/gorun/internal/llm"
)

// runWeb serves the web UI until gorun is stopped.
func runWeb(o *options, s session) {
	web.Version = version
	web.Run(o.filename, s.logPath, o.live)
}

// pullModel downloads the assistant's model and the library that runs it, and returns where they are.
func pullModel(ctx context.Context) (libs, model string, err error) {
	return llm.Pull(ctx, llm.Dir(), os.Stderr)
}
