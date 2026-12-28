//go:build !js

package gorun

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
)

// startLocal runs command on this machine, giving it stdin, and returns what it printed.
func (t *TaskExec) startLocal(ctx context.Context, command string, stdin io.Reader) ([]byte, []byte, error) {
	name, args := t.task.localArgs(command, stdin != nil)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = t.task.WorkDir
	configureCommand(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, &stdout, &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func runLocalProbe(ctx context.Context, command string) (string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sh", "-c", command).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return string(out), exit.ExitCode(), nil
	}
	return string(out), 0, err
}
