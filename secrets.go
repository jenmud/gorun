package gorun

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
)

// hiddenText stands in for a secret's value in whatever a run reports.
const hiddenText = "***"

// minHiddenEnv is the shortest value from gorun's environment that a run hides. Shorter ones are
// likely settings, such as "true", that would blank out ordinary output.
const minHiddenEnv = 8

// SecretFunc looks up a saved secret by name, and reports whether there is one. history.Store's
// Secret method is one: it reads the secrets gorun secret and the web UI save.
type SecretFunc func(name string) (value string, ok bool, err error)

// runSecrets fills in one run's $NAME references, and hides the secret values it handed out from
// the run's events, logs and errors.
type runSecrets struct {
	lookup SecretFunc

	mu     sync.RWMutex
	found  map[string]secretValue // by name, so a run sees one value for each
	hidden map[string]bool        // the texts to hide
	hide   *strings.Replacer      // nil when there is nothing to hide
	err    error                  // the first saved secret that couldn't be read
}

type secretValue struct {
	text string
	ok   bool
}

func newRunSecrets(lookup SecretFunc) *runSecrets {
	return &runSecrets{lookup: lookup, found: map[string]secretValue{}, hidden: map[string]bool{}}
}

// value is what $name stands for in the setting called key: the saved secret, else the variable
// in gorun's environment.
func (r *runSecrets) value(name, key string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, seen := r.found[name]
	if !seen {
		var saved bool
		var err error
		if r.lookup != nil {
			v.text, saved, err = r.lookup(strings.ToUpper(name))
		}
		v.ok = saved
		if saved {
			r.hideText(v.text)
		} else if v.text, v.ok = os.LookupEnv(name); !v.ok && err != nil && r.err == nil {
			r.err = fmt.Errorf("secret %s: %w", name, err)
		}
		r.found[name] = v
	}
	if len(v.text) >= minHiddenEnv && (secretKey.MatchString(name) || secretKey.MatchString(key)) {
		r.hideText(v.text)
	}
	return v.text, v.ok
}

// expand fills in $NAME and ${NAME} in the value of the envvar called key; $$ is a literal $.
func (r *runSecrets) expand(key, value string) string {
	return os.Expand(value, func(name string) string {
		if name == "$" {
			return "$"
		}
		v, _ := r.value(name, key)
		return v
	})
}

// failure is the first saved secret that couldn't be read, if any.
func (r *runSecrets) failure() error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.err
}

// hideText hides v and the forms it commonly turns up in: each line of a key, quoted for a
// shell, in a URL, in JSON and in base64. The caller holds r.mu.
func (r *runSecrets) hideText(v string) {
	if v == "" || r.hidden[v] {
		return
	}
	add := func(s string) {
		if s != "" {
			r.hidden[s] = true
		}
	}
	add(v)
	add(strings.ReplaceAll(v, "'", `'\''`))
	add(url.QueryEscape(v))
	add(url.PathEscape(v))
	add(base64.StdEncoding.EncodeToString([]byte(v)))
	if j, err := json.Marshal(v); err == nil {
		add(strings.Trim(string(j), `"`))
	}
	if strings.Contains(v, "\n") {
		for line := range strings.Lines(v) {
			// not a key's BEGIN and END lines, which say nothing
			if line = strings.TrimSpace(line); len(line) >= minHiddenEnv && !strings.HasPrefix(line, "-----") {
				add(line)
			}
		}
	}
	// longest first, so a secret inside another doesn't leave the rest of it showing
	texts := slices.SortedFunc(maps.Keys(r.hidden), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a, b))
	})
	pairs := make([]string, 0, 2*len(texts))
	for _, t := range texts {
		pairs = append(pairs, t, hiddenText)
	}
	r.hide = strings.NewReplacer(pairs...)
}

// text is s with the run's secrets hidden. A nil r hides nothing.
func (r *runSecrets) text(s string) string {
	if r == nil || s == "" {
		return s
	}
	r.mu.RLock()
	hide := r.hide
	r.mu.RUnlock()
	if hide == nil {
		return s
	}
	return hide.Replace(s)
}

// hiddenError is an error whose message had a secret in it.
type hiddenError struct {
	msg string
	err error
}

func (e hiddenError) Error() string { return e.msg }
func (e hiddenError) Unwrap() error { return e.err }

// error is err with the run's secrets hidden from its message.
func (r *runSecrets) error(err error) error {
	if err == nil {
		return nil
	}
	if msg := err.Error(); r.text(msg) != msg {
		return hiddenError{r.text(msg), err}
	}
	return err
}

// step is a check's or verify's result with the run's secrets hidden.
func (r *runSecrets) step(s *StepResult) *StepResult {
	if s == nil {
		return nil
	}
	out := *s
	out.Command, out.Stdout, out.Stderr = r.text(s.Command), r.text(s.Stdout), r.text(s.Stderr)
	return &out
}

// any is a template variable's value with the run's secrets hidden, copied where it holds others.
func (r *runSecrets) any(v any) any {
	switch v := v.(type) {
	case string:
		return r.text(v)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = r.any(item)
		}
		return out
	case map[string]any:
		return r.vars(v)
	case []map[string]any:
		out := make([]map[string]any, len(v))
		for i, item := range v {
			out[i] = r.vars(item)
		}
		return out
	}
	return v
}

func (r *runSecrets) vars(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = r.any(v)
	}
	return out
}

func (r *runSecrets) env(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = r.text(v)
	}
	return out
}

// event is ev with the run's secrets hidden. Every event passes through here on its way to
// OnEvent, the Recorder and NATS, so none of what reads them (the live view, the history, the web
// UI, webhooks and the assistant) sees a value.
func (r *runSecrets) event(ev any) any {
	r.mu.RLock()
	nothing := r.hide == nil
	r.mu.RUnlock()
	if nothing {
		return ev
	}
	switch e := ev.(type) {
	case ProcessStartedEvent:
		e.EnvVars, e.Vars = r.env(e.EnvVars), r.vars(e.Vars)
		return e
	case PlanEvent:
		e.EnvVars, e.Vars = r.env(e.EnvVars), r.vars(e.Vars)
		e.TaskMeta = slices.Clone(e.TaskMeta)
		for i := range e.TaskMeta {
			m := &e.TaskMeta[i]
			m.Description, m.Details = r.text(m.Description), r.text(m.Details)
			m.Check, m.Verify = r.text(m.Check), r.text(m.Verify)
			m.Copies = slices.Clone(m.Copies)
			for j := range m.Copies {
				m.Copies[j] = r.text(m.Copies[j])
			}
		}
		return e
	case TaskEvent:
		e.Stdout, e.Stderr, e.Command = r.text(e.Stdout), r.text(e.Stderr), r.text(e.Command)
		e.EnvVars, e.Vars = r.env(e.EnvVars), r.vars(e.Vars)
		e.Check, e.Verify, e.Err = r.step(e.Check), r.step(e.Verify), r.error(e.Err)
		return e
	case ServerErrorEvent:
		e.Err = r.error(e.Err)
		return e
	case CopyProgressEvent:
		e.File = r.text(e.File)
		return e
	}
	return ev
}

// SecretRef is a name that envvars or an SSH password read with $NAME.
type SecretRef struct {
	Name   string
	UsedBy []string // where, such as "task deploy" or "server web-1", in the Gorunfile's order
}

// SecretRefs lists the names the Gorunfile's envvars and SSH passwords read with $NAME, sorted.
// Each is a saved secret or a variable in gorun's environment.
func (c *Config) SecretRefs() []SecretRef {
	used := map[string][]string{}
	note := func(by, value string) {
		os.Expand(value, func(name string) string {
			if envName.MatchString(name) && !slices.Contains(used[name], by) {
				used[name] = append(used[name], by)
			}
			return ""
		})
	}
	// skip holds the values set for more than this one, which are noted where they are set
	noteEnv := func(by string, env map[string]string, skip ...map[string]string) {
		for _, k := range slices.Sorted(maps.Keys(env)) {
			if !slices.ContainsFunc(skip, func(m map[string]string) bool { return m[k] == env[k] }) {
				note(by, env[k])
			}
		}
	}
	noteEnv("every task", c.EnvVars)
	for _, n := range slices.Sorted(maps.Keys(c.Tasks)) {
		t := c.Tasks[n]
		noteEnv("task "+n, t.EnvVars)
		for _, f := range t.VariantFamilies() {
			noteEnv("task "+n, t.variant(f).EnvVars)
		}
	}
	for _, n := range slices.Sorted(maps.Keys(c.Groups)) {
		noteEnv("group "+n, c.Groups[n].EnvVars)
		if ref := passwordRef(c.Groups[n].SSH.Password); ref != "" {
			note("group "+n, "$"+ref)
		}
	}
	for _, s := range c.Servers {
		skip := []map[string]string{c.EnvVars}
		groupPassword := false
		for _, g := range s.Groups {
			skip = append(skip, c.Groups[g].EnvVars)
			groupPassword = groupPassword || c.Groups[g].SSH.Password == s.SSH.Password
		}
		noteEnv("server "+s.Name, s.EnvVars, skip...)
		if ref := passwordRef(s.SSH.Password); ref != "" && !groupPassword {
			note("server "+s.Name, "$"+ref)
		}
	}
	out := make([]SecretRef, 0, len(used))
	for _, n := range slices.Sorted(maps.Keys(used)) {
		out = append(out, SecretRef{n, used[n]})
	}
	return out
}

// passwordRef is the name an SSH password written as $NAME or ${NAME} reads, or "" for a password
// written out, which may have a $ in it.
func passwordRef(password string) string {
	name, ok := strings.CutPrefix(password, "$")
	if !ok {
		return ""
	}
	if inner, ok := strings.CutPrefix(name, "{"); ok {
		if name, ok = strings.CutSuffix(inner, "}"); !ok {
			return ""
		}
	}
	if !envName.MatchString(name) {
		return ""
	}
	return name
}

// password is the server's SSH password, with a $NAME one filled in. unset is the name when
// nothing is saved or set under it: the password is then used as written.
func (s Server) password() (password, unset string, err error) {
	ref := passwordRef(s.SSH.Password)
	if ref == "" {
		return s.SSH.Password, "", nil
	}
	r := s.run
	if r == nil { // outside a run, as when Doctor connects
		r = newRunSecrets(s.lookup)
	}
	v, ok := r.value(ref, "password")
	if !ok {
		return s.SSH.Password, ref, r.failure()
	}
	return v, "", nil
}
