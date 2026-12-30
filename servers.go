package gorun

import (
	"fmt"
	"net"
	"os"
	"strings"
)

// Server is a server to connect to and execute tasks.
type Server struct {
	LogLevel        string `toml:"log_level,omitempty"`
	MaxTaskParallel int    `toml:"max_task_parallel,omitzero"` // 0 (default) = one at a time; -1 = all at once
	Name            string `toml:"-"`                          // the <name> in [servers.hosts.<name>]
	Source          string `toml:"-"`                          // the file that defines it
	Hostname        string `toml:"hostname,omitempty"`
	SSH             SSH    `toml:"ssh,omitempty"`

	// TaskNames are the tasks to run, by name. Load replaces them with the server's
	// final task list: its own tasks (or the global and group lists), plus AddTasks,
	// minus SkipTasks, with bundles expanded.
	TaskNames []string `toml:"tasks"`

	// Groups are the [server_groups.<name>] this server joins, in order. Load applies
	// their defaults to the server.
	Groups []string `toml:"groups,omitempty"`

	// Tags label the server for -t selection. Load adds its groups' tags.
	Tags []string `toml:"tags,omitempty"`

	// EnvVars are exported to every task on this server. Load merges in its groups'
	// envvars; a task's own envvars still win.
	EnvVars map[string]string `toml:"envvars,omitempty"`

	// Vars are template variables for this server (and its tasks). Load merges in its
	// groups' vars; a task's own vars still win in its templates.
	Vars map[string]any `toml:"vars,omitempty"`

	// Raw keeps the server's own vars and envvars exactly as written, with no templating.
	Raw bool `toml:"raw,omitempty"`

	// AddTasks are appended to the server's task list and SkipTasks removed from it.
	AddTasks  []string `toml:"add_tasks,omitempty"`
	SkipTasks []string `toml:"skip_tasks,omitempty"`

	// Distro is the server's distribution or family (ubuntu, rocky, redhat, ...), for a server
	// whose /etc/os-release gorun can't or shouldn't read. Without it gorun reads that file,
	// when a task has distribution variants. Load takes it from the server's groups too.
	Distro string `toml:"distro,omitempty"`

	// OS is the distribution the server runs, filled in by Run when a task needs it, and seen
	// by templates as .OS.
	OS OS `toml:"-"`

	// Tasks is the resolved pipeline, including dependencies, set by ServerPipeline.
	Tasks []Task `toml:"-"`

	lookup SecretFunc  // Config.Secrets, set by Load, for an SSH password written as $NAME
	run    *runSecrets // the run's secrets, set by Run; without it templates see only gorun's environment
}

// IsLocal reports whether the server runs on the local machine (no SSH configured).
func (s Server) IsLocal() bool {
	return s.SSH == (SSH{})
}

// IsRemoteHost reports whether hostname names another machine than the one gorun runs on. An
// empty one doesn't.
func IsRemoteHost(hostname string) bool {
	if hostname == "" || strings.EqualFold(hostname, "localhost") {
		return false
	}
	if ip := net.ParseIP(hostname); ip != nil {
		return !ip.IsLoopback()
	}
	me, err := os.Hostname()
	return err != nil || !strings.EqualFold(hostname, me)
}

// addSSHTable says how to make a server run over SSH.
func addSSHTable(name string) string {
	return fmt.Sprintf("add [servers.hosts.%s.ssh] with a username", name)
}

// Address formats a server's connection address for display ("local" when no SSH is configured).
func (s Server) Address() string {
	if s.SSH == (SSH{}) {
		return "local"
	}

	port := s.SSH.Port
	if port == 0 {
		port = 22
	}

	return fmt.Sprintf("%s:%d", s.Hostname, port)
}

// LocalServer is a ready-to-use Server that runs tasks on the local machine.
var LocalServer = Server{Name: "local"}
