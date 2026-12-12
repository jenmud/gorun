package websrv

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"

	"github.com/jenmud/gorun"
)

// trialRun tries the checks of the tasks a model writes on one server, for gorun.Assistant.Try
// and the chat's repairs, and keeps the latest trial for the reply and the kept answer.
type trialRun struct {
	cfg    *gorun.Config
	server string
	last   *gorun.Trial
}

// try runs the checks of tasks on the server. Only broken checks are an error: a server that
// can't be reached isn't the model's to fix, so it is noted in the trial instead.
func (t *trialRun) try(ctx context.Context, tasks string) error {
	trial, err := t.cfg.TryChecks(ctx, tasks, t.server)
	if err != nil {
		t.last = &gorun.Trial{Server: t.server, Note: "Couldn't try them: " + err.Error()}
		return nil
	}
	t.last = trial
	return trial.Err()
}

// summary is how the latest trial went, for a person, and whether a check is broken.
func (t *trialRun) summary() (string, bool) {
	if t == nil || t.last == nil {
		return "", false
	}
	return t.last.Summary(), t.last.Err() != nil
}

// json is the latest trial for a kept answer, or "".
func (t *trialRun) json() string {
	if t == nil || t.last == nil {
		return ""
	}
	data, _ := json.Marshal(t.last)
	return string(data)
}

// trialFor is what tries tasks' checks on the server called server, or nil when server is
// empty or they can't be tried, with a note saying why (no full stop). Trying runs commands on
// the server, so, like starting a run, it needs a signed-in user.
func (a *app) trialFor(r *http.Request, cfg *gorun.Config, server string) (*trialRun, string) {
	if server == "" || cfg == nil {
		return nil, ""
	}
	user := a.auth.user(r).Name
	if user == "" {
		return nil, "Sign in to try the checks on a server"
	}
	if !slices.ContainsFunc(cfg.Servers, func(s gorun.Server) bool { return s.Name == server }) {
		return nil, "The Gorunfile has no server called " + server + ", so the checks weren't tried"
	}
	slog.InfoContext(r.Context(), "trying generated tasks' checks", "server", server, "by", user)
	return &trialRun{cfg: cfg, server: server}, ""
}

// serverNames are the servers tasks' checks can be tried on.
func serverNames(cfg *gorun.Config) []string {
	if cfg == nil {
		return nil
	}
	var names []string
	for _, s := range cfg.Servers {
		names = append(names, s.Name)
	}
	return names
}
