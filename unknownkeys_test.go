package gorun

import (
	"strings"
	"testing"
)

func TestUnknownKeysNameTheLineAndTheKeyMeant(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"alias", "[tasks.bad]\ncmd = \"true\"\nneeds = [\"a\"]\n", `tasks.bad.needs on line 3 (did you mean "depends_on"?)`},
		{"typo", "[tasks.a]\ncmd_flie = \"x\"\n", `tasks.a.cmd_flie on line 2 (did you mean "cmd_file"?)`},
		{"nothing close", "[tasks.a]\ncmd = \"true\"\nxyzzyplugh = 1\n", "unknown keys: tasks.a.xyzzyplugh on line 3"},
		{"top level", "titel = \"x\"\n", `titel on line 1 (did you mean "title"?)`},
		{"quoted name", "[tasks.\"a.b\"]\n# note\ncommand = \"x\"\n", `on line 3 (did you mean "cmd"?)`},
		{"inline table", "[servers.hosts.w]\nssh = { user = \"u\" }\n", `servers.hosts.w.ssh.user on line 2 (did you mean "username"?)`},
		{"dotted key", "[servers.hosts.w]\nssh.user = \"u\"\n", `ssh.user on line 2 (did you mean "username"?)`},
		{"copy", "[tasks.a]\n[[tasks.a.copy]]\nsource = \"x\"\n", `tasks.a.copy.source on line 3 (did you mean "src"?)`},
		{"header with a comment", "[tasks.a] # first\ndeps = []\n", `tasks.a.deps on line 2 (did you mean "depends_on"?)`},
		{"text in a multi-line string", "[tasks.a]\ncmd = \"\"\"\nneeds = 1\n[tasks.b]\n\"\"\"\nneeds = []\n", "tasks.a.needs on line 6"},
		{"each repeat has its line", "[[schedule]]\ncorn = \"x\"\n[[schedule]]\ncorn = \"y\"\n", `schedule.corn on line 2 (did you mean "cron"?), schedule.corn on line 4`},
		{"server outside hosts", "[servers.web1]\nhostname = \"x\"\n", "servers.web1 on line 1 (a server is written [servers.hosts.web1])"},
		{"windows line ends", "[tasks.a]\r\nneeds = []\r\n", "tasks.a.needs on line 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var c Config
			err := c.Load(strings.NewReader(tt.src))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v\nwant %s", err, tt.want)
			}
			if tt.name == "server outside hosts" && strings.Contains(err.Error(), "hostname") {
				t.Errorf("one unknown table is reported twice: %v", err)
			}
		})
	}
}

func TestRunNamesTheServerWithNoTasks(t *testing.T) {
	var c Config
	src := "[tasks.a]\ncmd = \"true\"\n[servers.hosts.web]\n[servers.hosts.web.ssh]\nusername = \"u\"\n[servers.hosts.db]\ntasks = [\"a\"]\n[servers.hosts.db.ssh]\nusername = \"u\"\n"
	if err := c.Load(strings.NewReader(src)); err != nil {
		t.Fatal(err)
	}
	for _, s := range c.Servers {
		if s.Name != "web" {
			continue
		}
		if err := c.Run(t.Context(), s); err == nil || !strings.Contains(err.Error(), `no tasks to run: "web" has none`) {
			t.Errorf("error = %v", err)
		}
	}
}
