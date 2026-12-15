package websrv

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/envvars"
	"github.com/jenmud/gorun/internal/store"
)

// Inbound webhooks: POST /hooks/<token> starts a run, so a git push, a CI pipeline or an alert
// can deploy or fix something without anyone signing in. A token stands in for the signed-in
// user: it is limited to the Gorunfiles and servers it was made for, and can be tied to one task
// list, bundle or schedule. Only the token's SHA-256 hash is kept.

const (
	hookTokenPrefix = "gorun_"
	hookBodyLimit   = 1 << 20 // a GitHub push payload is well under this
	hookCallsShown  = 50
)

// hookRequest is what a call may ask for, from its JSON body or its query string. Every field is
// optional: the token's own target and servers are the defaults.
type hookRequest struct {
	Gorunfile string   `json:"gorunfile"`
	Tasks     []string `json:"tasks"`
	Bundle    string   `json:"bundle"`
	Schedule  string   `json:"schedule"`
	Servers   []string `json:"servers"`
	Check     bool     `json:"check"`
	Force     bool     `json:"force"`
}

// hookError is a refused call: the status to answer with and why.
type hookError struct {
	status int
	msg    string
}

func (e *hookError) Error() string { return e.msg }

func hookErr(status int, format string, args ...any) error {
	return &hookError{status, fmt.Sprintf(format, args...)}
}

// newHookToken makes a token, and returns it with its hash and the prefix the page shows.
func newHookToken() (token, hash, prefix string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token = hookTokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	return token, hashHookToken(token), token[:len(hookTokenPrefix)+6]
}

// hashHookToken is how a token is kept. A token is 256 random bits, so a plain SHA-256 is enough
// and lets the call look it up directly.
func hashHookToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// hookTarget is what a token or a call runs: tasks, a bundle or a schedule, or with all empty,
// each server's own task list.
type hookTarget struct {
	Tasks    []string
	Bundle   string
	Schedule string
}

// parseHookTarget reads a token's stored target: "", "task:a,b", "bundle:name" or "schedule:name".
func parseHookTarget(s string) hookTarget {
	kind, val, _ := strings.Cut(s, ":")
	switch kind {
	case "task":
		return hookTarget{Tasks: splitList(val)}
	case "bundle":
		return hookTarget{Bundle: val}
	case "schedule":
		return hookTarget{Schedule: val}
	}
	return hookTarget{}
}

// String is the target as a token keeps it.
func (t hookTarget) String() string {
	switch {
	case len(t.Tasks) > 0:
		return "task:" + strings.Join(t.Tasks, ",")
	case t.Bundle != "":
		return "bundle:" + t.Bundle
	case t.Schedule != "":
		return "schedule:" + t.Schedule
	}
	return ""
}

func (t hookTarget) empty() bool { return t.String() == "" }

// splitList splits names separated by commas or spaces.
func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' })
}

// readHookRequest reads a call's JSON body, if it has one, then its query string, which wins.
// Fields gorun doesn't know, such as the rest of a GitHub payload, are ignored.
func readHookRequest(r *http.Request) (hookRequest, error) {
	var req hookRequest
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, hookBodyLimit))
	if err != nil {
		return req, hookErr(http.StatusRequestEntityTooLarge, "The body is over %d bytes.", hookBodyLimit)
	}
	if len(strings.TrimSpace(string(body))) > 0 && strings.Contains(r.Header.Get("Content-Type"), "json") {
		if err := json.Unmarshal(body, &req); err != nil {
			// a payload whose fields have other types than gorun's, such as an alert's, still starts the token's run
			req = hookRequest{}
		}
	}
	q := r.URL.Query()
	if v := q.Get("gorunfile"); v != "" {
		req.Gorunfile = v
	}
	if v := q["task"]; len(v) > 0 {
		req.Tasks = v
	}
	if v := q.Get("bundle"); v != "" {
		req.Bundle = v
	}
	if v := q.Get("schedule"); v != "" {
		req.Schedule = v
	}
	if v := q["server"]; len(v) > 0 {
		req.Servers = v
	}
	req.Check = req.Check || truthy(q.Get("check"))
	req.Force = req.Force || truthy(q.Get("force"))
	return req, nil
}

func truthy(s string) bool {
	return s == "1" || strings.EqualFold(s, "true") || strings.EqualFold(s, "yes")
}

// hookHandler starts a run for a token. It answers 202 with the run's id and link, or an error
// as JSON; every call with a known token is kept in the call log.
func (a *app) hookHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if a.store == nil {
		writeHookJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "The history database isn't open, so there are no webhook tokens."})
		return
	}
	tok, found, err := a.store.HookTokenByHash(ctx, hashHookToken(r.PathValue("token")))
	if err != nil {
		slog.ErrorContext(ctx, "webhook: read the token", "error", err)
		writeHookJSON(w, http.StatusInternalServerError, map[string]any{"error": "Couldn't read the tokens."})
		return
	}
	if !found {
		slog.WarnContext(ctx, "webhook: unknown token", "client", r.RemoteAddr)
		writeHookJSON(w, http.StatusNotFound, map[string]any{"error": "Unknown token."})
		return
	}

	now := time.Now()
	call := store.HookCall{TokenID: tok.ID, TokenName: tok.Name, CalledAt: now, Client: webOrigin(r).Client}
	uuid, servers, tasks, err := a.startHookRun(r, tok)
	status := http.StatusAccepted
	resp := map[string]any{}
	if err != nil {
		var he *hookError
		status = http.StatusInternalServerError
		if errors.As(err, &he) {
			status = he.status
		}
		call.Message = err.Error()
		resp["error"] = err.Error()
	} else {
		call.RunID = uuid
		call.Message = fmt.Sprintf("Started on %d server(s).", len(servers))
		resp["run_id"], resp["servers"], resp["tasks"] = uuid, servers, tasks
		if base := a.baseURL(r); base != "" {
			resp["url"] = base + "/history/" + uuid
		}
	}
	call.Status = status
	if err := a.store.AddHookCall(ctx, call); err != nil {
		slog.ErrorContext(ctx, "webhook: record the call", "error", err)
	}
	if err := a.store.TouchHookToken(ctx, tok.ID, now); err != nil {
		slog.ErrorContext(ctx, "webhook: note the token's use", "error", err)
	}
	slog.InfoContext(ctx, "webhook call", "token", tok.Name, "status", status, "run", uuid, "client", call.Client)
	writeHookJSON(w, status, resp)
}

// startHookRun checks what the call asks for against its token, then starts the run. It returns
// the run's UUID, its servers and the tasks it picked (none means each server's own list).
func (a *app) startHookRun(r *http.Request, tok store.HookToken) (string, []string, []string, error) {
	if a.noFile {
		return "", nil, nil, hookErr(http.StatusConflict, "This gorun web has no Gorunfile, so it can't start runs.")
	}
	req, err := readHookRequest(r)
	if err != nil {
		return "", nil, nil, err
	}
	path, err := a.hookGorunfile(tok, req.Gorunfile)
	if err != nil {
		return "", nil, nil, err
	}

	asked := hookTarget{Tasks: req.Tasks, Bundle: req.Bundle, Schedule: req.Schedule}
	n := 0
	for _, set := range []bool{len(asked.Tasks) > 0, asked.Bundle != "", asked.Schedule != ""} {
		if set {
			n++
		}
	}
	if n > 1 {
		return "", nil, nil, hookErr(http.StatusBadRequest, "Ask for tasks, a bundle or a schedule, not more than one.")
	}
	target := asked
	if tok.Target != "" {
		fixed := parseHookTarget(tok.Target)
		if !asked.empty() && asked.String() != fixed.String() {
			return "", nil, nil, hookErr(http.StatusForbidden, "This token runs %s only.", describeTarget(fixed))
		}
		target = fixed
	}

	cfg := a.newConfig()
	if err := cfg.LoadFile(path); err != nil {
		return "", nil, nil, hookErr(http.StatusConflict, "The Gorunfile doesn't load: %v", err)
	}
	var tasks, bundles []string
	switch {
	case len(target.Tasks) > 0:
		tasks = target.Tasks
	case target.Bundle != "":
		bundles = []string{target.Bundle}
	case target.Schedule != "":
		i := slices.IndexFunc(cfg.Schedules, func(s gorun.Schedule) bool { return s.Name == target.Schedule })
		if i < 0 {
			return "", nil, nil, hookErr(http.StatusNotFound, "The Gorunfile has no schedule called %q.", target.Schedule)
		}
		// as the schedule does when it fires: its target on every server
		t := cfg.Schedules[i].Target
		if b, ok := strings.CutPrefix(t, gorun.BundlePrefix); ok {
			bundles = []string{b}
		} else {
			tasks = []string{t}
		}
	}

	names, err := hookServers(cfg, tok.Servers, req.Servers)
	if err != nil {
		return "", nil, nil, err
	}
	run, servers, err := planRun(a.newConfig(), path, names, tasks, bundles)
	if err != nil {
		return "", nil, nil, hookErr(http.StatusBadRequest, "%v", err)
	}
	run.Force, run.CheckOnly = req.Force, req.Check
	if run.Force && run.CheckOnly {
		return "", nil, nil, hookErr(http.StatusBadRequest, "Force and check only can't be used together.")
	}
	o := webOrigin(r)
	o.Trigger, o.WebUser = "webhook", ""
	o.Labels = map[string]string{"webhook": tok.Name}
	if target.Schedule != "" {
		o.Labels["schedule"] = target.Schedule
	}
	run.Origin = o
	if a.nc == nil {
		run.Recorder = a // as scheduled runs do, so the run reaches the history without NATS
	}
	ran := make([]string, len(servers))
	for i, s := range servers {
		ran[i] = s.Name
	}
	return a.launch(run, "hook", servers), ran, run.SelectedTasks, nil
}

// hookGorunfile is the Gorunfile a call runs: the stored one it names, or the token's only one,
// or the open one, when the token may run it.
func (a *app) hookGorunfile(tok store.HookToken, asked string) (string, error) {
	a.mu.Lock()
	path := a.cfgPath
	a.mu.Unlock()
	if !a.keepsStored {
		if asked != "" {
			return "", hookErr(http.StatusBadRequest, "This gorun web runs one Gorunfile; leave gorunfile out.")
		}
		if path == "" {
			return "", hookErr(http.StatusConflict, "No Gorunfile is loaded.")
		}
		return path, nil
	}
	name := asked
	if name == "" && len(tok.Gorunfiles) == 1 {
		name = tok.Gorunfiles[0]
	}
	if name == "" {
		name = a.currentStored()
	}
	if len(tok.Gorunfiles) > 0 && !slices.Contains(tok.Gorunfiles, name) {
		return "", hookErr(http.StatusForbidden, "This token may not run the Gorunfile %q.", name)
	}
	if _, err := a.storedText(name); err != nil {
		return "", hookErr(http.StatusNotFound, "There is no stored Gorunfile called %q.", name)
	}
	return gorun.StoredPath(name), nil
}

// hookServers is the servers a call runs on: the ones it names, each of which the token must
// allow, or else every server in the Gorunfile the token allows.
func hookServers(cfg *gorun.Config, allowed, asked []string) ([]string, error) {
	var all []string
	for _, s := range cfg.Servers {
		all = append(all, s.Name)
	}
	if len(asked) > 0 {
		for _, n := range asked {
			if len(allowed) > 0 && !slices.Contains(allowed, n) {
				return nil, hookErr(http.StatusForbidden, "This token may not run on %q.", n)
			}
			if !slices.Contains(all, n) {
				return nil, hookErr(http.StatusBadRequest, "The Gorunfile has no server called %q.", n)
			}
		}
		return asked, nil
	}
	if len(allowed) == 0 {
		return all, nil
	}
	var out []string
	for _, n := range all {
		if slices.Contains(allowed, n) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return nil, hookErr(http.StatusConflict, "None of this token's servers (%s) are in the Gorunfile.", strings.Join(allowed, ", "))
	}
	return out, nil
}

// describeTarget is a target as a message says it.
func describeTarget(t hookTarget) string {
	switch {
	case len(t.Tasks) > 0:
		return "the tasks " + strings.Join(t.Tasks, ", ")
	case t.Bundle != "":
		return "the bundle " + t.Bundle
	case t.Schedule != "":
		return "the schedule " + t.Schedule
	}
	return "each server's own tasks"
}

func writeHookJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// baseURL is the web UI's address for links: GORUN_PUBLIC_URL, or else the address r came to.
func (a *app) baseURL(r *http.Request) string {
	if u := strings.TrimRight(envvars.Get("GORUN_PUBLIC_URL"), "/"); u != "" {
		return u
	}
	if r == nil || r.Host == "" {
		return ""
	}
	scheme := "http"
	if secure(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
