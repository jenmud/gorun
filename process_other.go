//go:build !unix && !windows

package gorun

import "os/exec"

// configureCommand has nothing to set up here. This is for WebAssembly, where gorun can load and
// check a Gorunfile (the website's playground does, in the browser) but can't start a process.
func configureCommand(*exec.Cmd) {}
