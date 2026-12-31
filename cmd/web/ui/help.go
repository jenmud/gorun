package ui

// HelpRow is one line of a cheat sheet: what to type, and what it does.
type HelpRow struct{ Code, Text string }

// HelpPart is a part of the Help page, by its anchor; the pages' ? links point at these.
type HelpPart struct{ ID, Title string }

var helpSteps = []HelpPart{
	{"setup", "Get started in three steps"}, {"gorunfiles", "Open a Gorunfile"}, {"init", "Or set one up with questions"}, {"users", "Add yourself as a user"},
	{"servers", "Add servers"}, {"tasks", "Add a task"}, {"library", "Use the task library"},
	{"editor", "Write it in the editor"}, {"vim", "Vim keys"}, {"raw", "Raw mode"},
	{"secrets", "Save passwords and keys"},
	{"bundles", "Group tasks into bundles"}, {"doctor", "Check servers and the file"}, {"run", "Run it"}, {"live", "Watch it live"},
	{"map", "See your servers on the map"}, {"stats", "Read the stats"},
	{"history", "Look back in History"}, {"schedules", "Schedule it"}, {"assistant", "Ask the assistant"},
	{"webhooks", "Start runs and hear about them with webhooks"}, {"phone", "Use it on a phone"},
}

var helpSheets = []HelpPart{
	{"templates", "Templates"}, {"task-keys", "Task settings"}, {"server-keys", "Servers, groups and bundles"},
	{"copies", "Files to copy"}, {"cron", "Cron"}, {"serve", "Starting it, and secrets"},
	{"editor-keys", "Editor keys"}, {"vim-keys", "Vim keys"}, {"options", "Every Gorunfile option"},
}

var helpTemplates = []HelpRow{
	{`{{ .Name }}`, "the server's name, such as web-1"},
	{`{{ .Hostname }}`, "the address gorun connects to"},
	{`{{ .SSH.User }}  {{ .SSH.Port }}`, "the SSH user and port"},
	{`{{ range .Tags }}{{ . }} {{ end }}`, "the server's tags"},
	{`{{ .Server.Vars.port }}`, "a server var: set on the server, its groups, a bundle or the whole file"},
	{`{{ .vars.port }}`, "one of the task's own vars"},
	{`{{ index .EnvVars "REGION" }}`, "one of the server's env vars"},
	{`{{ index .vars.backends 0 }}`, "an item of a list, or a key of a table"},
	{`{{ range $i, $b := .vars.backends }}{{ $b.host }}{{ end }}`, "loop over a list; $i is its index"},
	{`{{ range .vars.backends }}{{ .host }}{{ end }}`, "inside range, . is the item"},
	{`{{ $.vars.port }}`, "$ is always the whole data, even inside range or with"},
	{`{{ with .vars.db }}{{ .host }}{{ end }}`, "with sets . to a value, and skips it when empty"},
	{`{{ $d := .vars.db }}{{ $d.user }}`, "keep a value in a variable"},
	{`{{ if eq .Name "web-1" }}a{{ else if .vars.debug }}b{{ else }}c{{ end }}`, "choose; eq, ne, lt, le, gt, ge compare, and, or, not combine"},
	{`{{ printf "%s:%d" .Hostname .vars.port }}`, "format values together"},
	{`{{ len .vars.backends }}`, "how many items"},
	{`{{- .Name -}}`, "a - trims the spaces and line breaks next to it"},
	{`raw = true`, "on a task: no templates, so docker's own {{ .Names }} is kept as written"},
}

var helpTaskKeys = []HelpRow{
	{`cmd = "systemctl restart nginx"`, "the command, run with sh on the server"},
	{`check = "test -f /etc/nginx/ok"`, "runs first: exit 0 means nothing to do, and the task is unchanged"},
	{`verify = "curl -fsS localhost"`, "runs after: fails the task when the change didn't take"},
	{`depends_on = ["update"]`, "tasks that run first, on the same server"},
	{`sudo = true`, "run the command, check and verify with sudo -n"},
	{`timeout = "5m"`, "stop the task after this long (default 30m)"},
	{`retries = 3`, "try again when it fails; retry_delay waits between tries"},
	{`local = true`, "run on this machine only, never over SSH"},
	{`description = "Install nginx"`, "one line, shown in lists"},
	{`[tasks.web.vars]`, "the task's own template data, read as {{ .vars.name }}"},
	{`[tasks.web.envvars]`, "exported to the command; strings, templates allowed"},
	{`[[tasks.web.copy]]`, "a file or folder to copy first: src, dst or dir, mode, render"},
}

var helpServerKeys = []HelpRow{
	{`[servers.hosts.web-1]`, "a server; without an ssh table it is this machine"},
	{`hostname = "10.0.0.5"`, "the address (the name is used when unset)"},
	{`[servers.hosts.web-1.ssh]`, "username, port, identityfile, config_file"},
	{`groups = ["web"]`, "server groups it joins, in order"},
	{`tags = ["prod"]`, "for picking servers"},
	{`tasks = ["@webapp"]`, "its task list, tasks and @bundles"},
	{`add_tasks / skip_tasks`, "add to or take from the list its groups give"},
	{`[bundles.webapp]`, "tasks = [...]: a named list of tasks, run as @webapp"},
	{`[server_groups.web]`, "tags, tasks, vars, envvars and ssh shared by its servers"},
}

var helpCopies = []HelpRow{
	{`app.tar.gz -> /opt/app/app.tar.gz`, "copy a file"},
	{`conf/ -> /etc/myapp/`, "copy a folder, with everything in it"},
	{`template nginx.conf -> /etc/nginx/nginx.conf`, "fill the file in as a template for each server"},
	{`app.env -> /etc/app.env mode=0640 owner=app group=app`, "set the mode and owner (owner and group need sudo)"},
}

var helpCron = []HelpRow{
	{`*/15 * * * *`, "every 15 minutes"},
	{`0 * * * *`, "every hour, on the hour"},
	{`0 9 * * *`, "every day at 9:00"},
	{`0 9 * * 1`, "Mondays at 9:00"},
	{`15 8 * * 1-5`, "weekdays at 8:15"},
	{`0 3 * * 0`, "Sundays at 3:00"},
	{`0 4 1,15 * *`, "the 1st and 15th at 4:00"},
	{`0 0 1 1 *`, "once a year, 1 January"},
}

var helpEnv = []HelpRow{
	{`gorun web`, "serve the Gorunfile in this folder, writing edits back to it; with none, keep Gorunfiles in the history database"},
	{`gorun web -f FILE`, "serve another Gorunfile"},
	{`gorun web --live`, "only Live, Stats, History and Assistant, for runs started elsewhere"},
	{`gorun init`, "write a new Gorunfile from a few questions, checking each server, as Gorunfiles → Set one up does"},
	{`gorun why`, "why the newest failed run failed, and the likely fix"},
	{`gorun add --distro rocky`, "the task library, for one distribution, as the Library tab"},
	{`gorun add package:jq`, "write a task that installs jq; also service:, user:, folder: and file:"},
	{`gorun secret set DB_PASSWORD`, "save a password, token or key, encrypted, as the Secrets tab"},
	{`gorun doctor`, "check the Gorunfile, then that the servers are ready, as Check"},
	{`gorun doctor --no-ssh`, "check the Gorunfile for mistakes, as Check → The Gorunfile"},
	{`GORUN_ADDRESS=127.0.0.1:9090`, "where it listens (default :8080)"},
	{`GORUN_ADMIN_PASSWORD=...`, "a password that signs in as admin; without it the first start prints one"},
	{`GORUN_DB_PATH=postgres://...`, "the history database: an SQLite file, Postgres or MySQL"},
	{`GORUN_SECRET_KEY_FILE=/run/secrets/gorun-key`, "the key to the saved secrets, when it is kept apart from the database"},
	{`GORUN_LLM_URL=https://api.anthropic.com`, "the assistant asks Claude; the key goes in GORUN_LLM_API_KEY or ANTHROPIC_API_KEY"},
	{`GORUN_LLM_MODEL=claude-sonnet-5-5`, "which model answers (Claude: claude-opus-5-5 by default)"},
	{`GORUN_LLM_URL=http://localhost:11434/v1`, "the assistant asks a model server such as Ollama"},
	{`TOKEN = "${REGISTRY_TOKEN}"`, "in env vars: a saved secret, or a variable in gorun's environment, filled in when the task runs"},
}

var helpEditorKeys = []HelpRow{
	{"Ctrl+S", "save the form"},
	{"Ctrl+Space", "show completion"},
	{"Enter / Tab", "take the completion"},
	{"Ctrl+Z / Ctrl+Shift+Z", "undo / redo"},
	{"Ctrl+F", "find and replace"},
	{"Ctrl+D", "select the next match too"},
	{"Alt+↑ / Alt+↓", "move the line up or down"},
	{"Ctrl+/", "comment or uncomment the line"},
	{"Tab / Shift+Tab", "indent / outdent"},
}

var helpVimKeys = []HelpRow{
	{":w   :wq   :x", "save the form"},
	{":q", "cancel: back to the list, or close the Add form"},
	{"i  a  o  O", "insert before, after, on a new line below, above"},
	{"Esc", "back to normal mode"},
	{"h j k l  w b e  0 $  gg G", "move"},
	{"dd  yy  p  P", "delete, copy, paste a line"},
	{"ciw  ci\"  dt,", "change a word, inside quotes, delete up to a comma"},
	{"v  V  Ctrl+V", "select characters, lines, a block"},
	{"u  Ctrl+R  .", "undo, redo, repeat"},
	{"/text  n  N", "search, next, previous"},
	{":s/old/new/g  :%s/old/new/g", "replace on the line, everywhere"},
}
