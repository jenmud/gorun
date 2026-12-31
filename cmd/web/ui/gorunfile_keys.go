package ui

import (
	"encoding/json"
	"strings"
)

// KeyTable is one kind of table in a Gorunfile and the keys it takes. Path names it as a header
// would, with * for a name: "tasks.*" is [tasks.<name>]; "" is the top level.
type KeyTable struct {
	Path   string     `json:"path"`
	Title  string     `json:"title"`
	Header string     `json:"header"` // how it is written, such as "[tasks.<name>]"
	Array  bool       `json:"array"`  // written [[...]], one per entry
	Keys   []TableKey `json:"keys"`
}

// TableKey is one key of a table: its name, the kind of value, the values it may take, and what
// it does.
type TableKey struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"` // string, template, bool, int, duration, list, tasks, table
	Values []string `json:"values,omitempty"`
	Help   string   `json:"help"`
}

var logLevels = []string{"debug", "info", "warn", "error"}

// distros are what distro takes: a family, or a distribution's ID.
var distros = []string{"debian", "redhat", "alpine", "arch", "ubuntu", "rhel", "rocky", "alma", "almalinux", "fedora", "centos", "ol"}

// taskSettings are the keys a task and each of its parts per distribution share.
var taskSettings = []TableKey{
	{"cmd", "template", nil, "The command, run with the shell on each server. A template, filled in per server."},
	{"cmd_file", "string", nil, "A local script to send and run instead of cmd, relative to the Gorunfile; filled in as a template."},
	{"check", "template", nil, "Runs first: exit 0 means nothing to do, so the task is skipped as unchanged."},
	{"verify", "template", nil, "Runs after the command: a non-zero exit fails the task."},
	{"shell", "string", nil, `The shell for local servers (default "sh -c").`},
	{"sudo", "bool", nil, "Run the command with sudo -n: the login needs passwordless sudo."},
	{"timeout", "duration", nil, `How long it may run, such as "5m" (default 30m); a timeout exits 124.`},
	{"envvars", "table", nil, `Env vars exported to the command; values are templates. Write secrets as "$NAME", and save them with gorun secret or on the Secrets page.`},
	{"vars", "table", nil, "Template data for this task, read as {{ .vars.name }}; may nest tables and lists."},
}

// GorunfileKeys is every table a Gorunfile has and the keys each takes, for the Help page and
// the editor's completion. TestGorunfileKeysCoverEveryField keeps it in step with the types.
var GorunfileKeys = []KeyTable{
	{Path: "", Title: "Top level", Header: "(no header)", Keys: []TableKey{
		{"title", "string", nil, "A name for the Gorunfile, shown in the picker, the TUI and the history."},
		{"include", "list", nil, `Files or globs to merge in, relative to this file; "git::<repo>//<path>?ref=<tag>" for a git repository, "stored::<name>" for one kept in the database.`},
		{"log_level", "string", logLevels, "How much gorun logs; servers and tasks inherit it."},
		{"max_parallel", "int", nil, "Servers at once; 0 (default) means all. -parallel N overrides it."},
		{"max_task_parallel", "int", nil, "Tasks at once per server; 0 (default) is one at a time, -1 all at once."},
		{"envvars", "table", nil, "Env vars for every task; a task's own win."},
		{"vars", "table", nil, "Template data for every server, read as {{ .Server.Vars.name }}."},
		{"raw", "bool", nil, "Keep the global vars and envvars exactly as written, not as templates."},
	}},
	{Path: "ssh", Title: "Global SSH", Header: "[ssh]", Keys: []TableKey{
		{"config_file", "string", nil, "An SSH config every host reads for its user, port, key and hostname. It makes every host use SSH."},
		{"config", "string", nil, "Another spelling of config_file."},
	}},
	{Path: "tasks.*", Title: "Tasks", Header: "[tasks.<name>]", Keys: append(append([]TableKey{}, taskSettings...), []TableKey{
		{"description", "string", nil, "One line, shown in lists, the picker and the live view."},
		{"details", "string", nil, "A longer explanation, shown when the task is opened."},
		{"depends_on", "tasks", nil, "Tasks that always run first, even when the server doesn't list them."},
		{"local", "bool", nil, "Run only on local servers (no SSH); without it, the task runs only over SSH."},
		{"rerun", "string", []string{"safe", "unsafe"}, "Whether running it again is safe; unsafe tasks are marked and never retried."},
		{"retries", "int", nil, "Extra tries after a failure (default 0)."},
		{"retry_delay", "duration", nil, `The wait before each retry (default 50ms; "0s" retries at once).`},
		{"retry_unsafe", "bool", nil, `Allow retries of a rerun = "unsafe" task.`},
		{"check_copies", "bool", nil, "Skip the task when the server already has every file it copies (MD5)."},
		{"log_level", "string", logLevels, "Log level for this task."},
		{"raw", "bool", nil, "No templates: the task's settings are used exactly as written."},
		{"copy", "table", nil, "File copies, as [[tasks.<name>.copy]] tables; also spelled copies, upload or files."},
	}...)},
	{Path: "tasks.*.copy", Title: "A task's copies", Header: "[[tasks.<name>.copy]]", Array: true, Keys: []TableKey{
		{"src", "string", nil, "A local file or folder (copied recursively), relative to the Gorunfile."},
		{"content", "template", nil, "Text to write instead of src; a template."},
		{"render", "bool", nil, "Fill the src file in as a template; files are sent as they are without it."},
		{"dst", "template", nil, "Where it goes on the server; a template."},
		{"dir", "template", nil, "A folder to copy src into, keeping its name, instead of dst."},
		{"mode", "string", nil, `Permission bits of the copied files, such as "0644" (perm is another spelling).`},
		{"owner", "string", nil, "Who owns them, as chown sets it: needs sudo on the task."},
		{"group", "string", nil, "Their group: needs sudo on the task."},
		{"raw", "bool", nil, "Keep this copy's dst and content exactly as written."},
	}},
	{Path: "tasks.*.debian", Title: "A task's part per distribution", Header: "[tasks.<name>.debian], .redhat, .alpine, .arch", Keys: append(append([]TableKey{}, taskSettings...),
		TableKey{"copy", "table", nil, "This family's copies, as [[tasks.<name>.debian.copy]] tables."}),
	},
	{Path: "bundles.*", Title: "Bundles", Header: "[bundles.<name>]", Keys: []TableKey{
		{"description", "string", nil, "One line, shown in the picker and the lists."},
		{"tasks", "tasks", nil, `Tasks and other "@bundles", in order.`},
		{"watch", "bool", nil, "Check regularly that servers still have it, and say when one needs a change."},
		{"watch_cron", "string", nil, `When to check, in five fields such as "0 */6 * * *"; default "0 7 * * *", every day at 07:00.`},
		{"watch_timezone", "string", nil, `The IANA zone of watch_cron, such as "Australia/Sydney"; default the zone gorun web runs in.`},
		{"vars", "table", nil, "Template data for the tasks it pulls in."},
		{"raw", "bool", nil, "Keep its vars exactly as written."},
	}},
	{Path: "server_groups.*", Title: "Server groups", Header: "[server_groups.<name>]", Keys: []TableKey{
		{"tags", "list", nil, "Tags its servers get, for picking them with -tag."},
		{"tasks", "tasks", nil, "Tasks and @bundles its servers run."},
		{"envvars", "table", nil, "Env vars for its servers' tasks."},
		{"vars", "table", nil, "Template data for its servers, read as {{ .Server.Vars.name }}."},
		{"log_level", "string", logLevels, "Log level for its servers."},
		{"distro", "string", distros, "Its servers' distribution, used instead of reading /etc/os-release."},
		{"raw", "bool", nil, "Keep its vars and envvars exactly as written."},
		{"ssh", "table", nil, "The login its servers share, as [server_groups.<name>.ssh]."},
	}},
	{Path: "servers", Title: "Servers", Header: "[servers]", Keys: []TableKey{
		{"tasks", "tasks", nil, "Tasks and @bundles every server runs."},
		{"hosts", "table", nil, "The servers, as [servers.hosts.<name>] tables."},
	}},
	{Path: "servers.hosts.*", Title: "A server", Header: "[servers.hosts.<name>]", Keys: []TableKey{
		{"hostname", "string", nil, "The address to connect to; the name is used when unset."},
		{"groups", "list", nil, "Server groups to join, in order."},
		{"tags", "list", nil, "Tags for picking servers with -tag."},
		{"tasks", "tasks", nil, "Replaces the global and group task lists."},
		{"add_tasks", "tasks", nil, "Tasks added to its list."},
		{"skip_tasks", "tasks", nil, "Tasks taken off its list."},
		{"envvars", "table", nil, "Env vars for every task on this server."},
		{"vars", "table", nil, "Template data for this server, read as {{ .Server.Vars.name }}."},
		{"log_level", "string", logLevels, "Log level for this server."},
		{"max_task_parallel", "int", nil, "Tasks at once on this server; -1 all at once."},
		{"distro", "string", distros, "Its distribution, used instead of reading /etc/os-release."},
		{"raw", "bool", nil, "Keep its vars and envvars exactly as written."},
		{"ssh", "table", nil, "How to log in, as [servers.hosts.<name>.ssh]; none means a local server."},
	}},
	{Path: "servers.hosts.*.ssh", Title: "A server's or group's SSH login", Header: "[servers.hosts.<name>.ssh], [server_groups.<name>.ssh]", Keys: []TableKey{
		{"username", "string", nil, "The user to log in as."},
		{"port", "int", nil, "The SSH port (default 22)."},
		{"identityfile", "string", nil, "The only private key to offer, such as ~/.ssh/id_ed25519. Unset, keys are found as ssh does."},
		{"password", "string", nil, `A password; write "$NAME" for a saved secret, or a variable in gorun's environment.`},
		{"config_file", "string", nil, "An SSH config file for the user, port, key and hostname it doesn't set."},
		{"config", "string", nil, "Another spelling of config_file."},
	}},
	{Path: "schedule", Title: "Schedules", Header: "[[schedule]]", Array: true, Keys: []TableKey{
		{"name", "string", nil, "Its name, unique in the Gorunfile."},
		{"description", "string", nil, "What it is for, shown on the Schedules page."},
		{"target", "tasks", nil, "A task, or a @bundle, to run."},
		{"cron", "string", nil, `Five fields: minute, hour, day of the month, month, weekday, such as "0 2 * * *". Set this or at.`},
		{"at", "string", nil, `One time, such as "2027-01-15T10:00", in the timezone.`},
		{"timezone", "string", nil, `An IANA zone, such as "Australia/Sydney"; default UTC.`},
		{"missed", "string", []string{"skip", "run"}, "What to do about a time missed while gorun web was down."},
	}},
}

// gorunfileKeysScript is GorunfileKeys as a JSON <script> element, for the editor's completion.
func gorunfileKeysScript() string {
	b, err := json.Marshal(GorunfileKeys)
	if err != nil {
		b = []byte("[]")
	}
	// nothing in it may end the element
	return `<script type="application/json" id="gorunfile-keys">` + strings.ReplaceAll(string(b), "</", `<\/`) + `</script>`
}
