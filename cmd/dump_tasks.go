package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jenmud/gorun"
)

// dumpTasks writes one file per task into dir. The file is named after the task
// and holds the (merged) environment as exports followed by the command the task
// would run on the remote host.
func dumpTasks(cfg *gorun.Config, dir string, servers map[string]gorun.Server, selectedTasks []string) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("dump-tasks requires a directory")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	wanted := func(name string) bool {
		return len(selectedTasks) == 0 || slices.Contains(selectedTasks, name)
	}
	// Prefer remote hosts over the local machine when rendering "the command the
	// task would execute on the remote host".
	ordered := slices.SortedFunc(maps.Values(servers), func(a, b gorun.Server) int {
		if a.IsLocal() != b.IsLocal() {
			if b.IsLocal() {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})

	seen := map[string]bool{}
	for _, server := range ordered {
		for _, task := range server.Tasks {
			if seen[task.Name] || !wanted(task.Name) {
				continue
			}
			seen[task.Name] = true
			if err := writeDumpedTask(cfg, dir, task, &server); err != nil {
				return err
			}
		}
	}

	// Tasks that are not part of any selected server's pipeline (for example
	// unassigned library tasks) are still dumped, rendered for the first server of
	// their own kind when there is one: local = true tasks only run locally.
	for _, name := range slices.Sorted(maps.Keys(cfg.Tasks)) {
		if seen[name] || !wanted(name) {
			continue
		}
		task := cfg.Tasks[name]
		var server *gorun.Server
		if i := slices.IndexFunc(ordered, func(s gorun.Server) bool { return s.IsLocal() == task.Local }); i >= 0 {
			server = &ordered[i]
		}
		if err := writeDumpedTask(cfg, dir, task, server); err != nil {
			return err
		}
	}
	return nil
}

// writeDumpedTask writes one task to dir as a runnable shell script, with its command rendered
// for server, or without one when it is nil.
func writeDumpedTask(cfg *gorun.Config, dir string, task gorun.Task, server *gorun.Server) error {
	task, err := task.ForServer(server) // filled in for the server, so the script is what runs
	if err != nil {
		return err
	}
	cmd, err := task.CommandFor(server)
	if err != nil && !strings.Contains(err.Error(), "has no command") {
		return err
	}

	layers := []map[string]string{cfg.EnvVars, task.EnvVars}
	if server != nil {
		layers = []map[string]string{cfg.EnvVars, server.EnvVars, task.EnvVars}
	}
	written := map[string]string{}
	for _, layer := range layers {
		for k, v := range layer {
			written[strings.ToUpper(k)] = v
		}
	}

	var b strings.Builder
	env := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(written)) {
		// a saved secret isn't decrypted into a file
		if name := savedSecretIn(cfg, written[k]); name != "" {
			fmt.Fprintf(&b, "# %s holds the saved secret %s: set it before running this\n", k, name)
			continue
		}
		env[k] = gorun.ExpandEnv(written[k])
	}
	if len(env) > 0 {
		line, err := gorun.EnvLine(env)
		if err != nil {
			return err
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	if cmd != "" {
		b.WriteString(cmd)
		if !strings.HasSuffix(cmd, "\n") {
			b.WriteByte('\n')
		}
	}

	path := filepath.Join(dir, task.Name)
	return os.WriteFile(path, []byte(b.String()), 0755)
}

// savedSecretIn is the first saved secret that value reads with $NAME, or "".
func savedSecretIn(cfg *gorun.Config, value string) string {
	found := ""
	if cfg.Secrets == nil {
		return found
	}
	os.Expand(value, func(name string) string {
		if _, ok, err := cfg.Secrets(name); found == "" && (ok || err != nil) {
			found = strings.ToUpper(name)
		}
		return ""
	})
	return found
}
