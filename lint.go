package gorun

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Severity is how much a Finding matters.
type Severity string

const (
	// SeverityError is a mistake that makes a run fail or a secret leak.
	SeverityError Severity = "error"
	// SeverityWarning is likely a mistake, or a risk.
	SeverityWarning Severity = "warning"
	// SeverityInfo is a suggestion.
	SeverityInfo Severity = "info"
)

// Finding is one thing Lint found in a Gorunfile.
type Finding struct {
	Severity Severity
	// Kind is the part of the Gorunfile: "task", "bundle", "server", "group", "schedule" or "file".
	Kind string
	// Name is the task, bundle, server, group or schedule it is about.
	Name string
	// Message says what is wrong and how to fix it.
	Message string
	// Line is the command line it is about, when it is about one.
	Line string
	// Tasks are the tasks it is about, when it is about several at once: Kind is then "file".
	Tasks []string
}

// Text is the message, with the tasks it is about when there are several.
func (f Finding) Text() string {
	if len(f.Tasks) == 0 {
		return f.Message
	}
	return f.Message + ": " + strings.Join(f.Tasks, ", ")
}

// String is the finding as one line.
func (f Finding) String() string {
	return fmt.Sprintf("%s: %s %s: %s", f.Severity, f.Kind, f.Name, f.Text())
}

var (
	secretKey   = regexp.MustCompile(`(?i)(pass(word|wd)?|secret|token|api[_-]?key|private[_-]?key)`)
	needsRoot   = regexp.MustCompile(`(^|[\s;&|(])(apt-get|apt|dpkg|dnf|yum|systemctl|useradd|usermod|groupadd|ufw|sysctl|mount|umount|timedatectl|hostnamectl|modprobe|chown|install)\s`)
	aptNoYes    = regexp.MustCompile(`(^|[\s;&|(])(apt(-get)?|dnf|yum)\s+(install|upgrade|dist-upgrade|remove|purge|update)\b`)
	pacmanAsks  = regexp.MustCompile(`(^|[\s;&|(])pacman\s+-S`)
	curlToShell = regexp.MustCompile(`(curl|wget)[^|]*\|\s*(sudo\s+)?(ba|da)?sh\b`)
)

// addFinding adds one finding, whose message is format filled in with args.
type addFinding func(sev Severity, kind, name, line, format string, args ...any)

// Lint finds mistakes and risks in the loaded Gorunfile that loading it doesn't: tasks nothing
// uses, commands that need sudo, secrets written into the file, tasks with no check or verify, missing
// files and a private key anyone can read. Call it after ResolvePaths, so the paths it checks
// are the ones a run uses. Findings come most serious first, then by where they are.
func (c *Config) Lint() []Finding {
	var out []Finding
	add := func(sev Severity, kind, name, line, format string, args ...any) {
		out = append(out, Finding{Severity: sev, Kind: kind, Name: name, Message: fmt.Sprintf(format, args...), Line: line})
	}

	used := c.usedTasks()
	for _, name := range slices.Sorted(maps.Keys(c.Tasks)) {
		t := c.Tasks[name]
		if !used[name] {
			add(SeverityInfo, "task", name, "", "no server, bundle, schedule or other task uses it, so it never runs unless you name it: gorun run %s", name)
		}
		lintTaskVariants(name, t, add)
	}

	for _, name := range slices.Sorted(maps.Keys(c.Bundles)) {
		if len(c.Bundles[name].Tasks) == 0 {
			add(SeverityWarning, "bundle", name, "", "has no tasks")
		}
		if b := c.Bundles[name]; !b.Watch && b.WatchCron+b.WatchTimezone != "" {
			add(SeverityWarning, "bundle", name, "", "says when to check it, but nothing does: add watch = true")
		}
		if _, ok := c.Tasks[name]; ok {
			add(SeverityError, "bundle", name, "", "a task has the same name, so gorun run %s can't tell which you mean; rename one", name)
		}
	}

	c.lintServers(add)
	c.lintFamilies(add)
	c.lintSecrets(add)

	for _, s := range c.Schedules {
		if s.Description == "" && s.Name != "" {
			add(SeverityInfo, "schedule", s.Name, "", "has no description, so the Schedules page can't say what it is for")
		}
	}

	out = append(out, c.lintChecks()...) // after the other warnings, which matter more

	rank := map[Severity]int{SeverityError: 0, SeverityWarning: 1, SeverityInfo: 2}
	slices.SortStableFunc(out, func(a, b Finding) int { return rank[a.Severity] - rank[b.Severity] })
	return out
}

// lintTaskVariants lints a task as each server runs it: once for each family it has its own
// settings for, and as it is for the others. A finding they share is reported once.
func lintTaskVariants(name string, t Task, add addFinding) {
	if !t.HasVariants() {
		lintTask(name, t, add)
		return
	}
	seen := map[string]bool{}
	once := func(prefix string) addFinding {
		return func(sev Severity, kind, name, line, format string, args ...any) {
			msg := fmt.Sprintf(format, args...)
			if seen[msg+line] {
				return
			}
			seen[msg+line] = true
			add(sev, kind, name, line, "%s%s", prefix, msg)
		}
	}
	for _, f := range t.VariantFamilies() {
		v, _ := t.ForOS(OS{Family: f})
		lintTask(name, v, once(""))
		text := strings.Join([]string{v.Cmd, v.Check, v.Verify}, "\n")
		for _, tf := range toolFamilies {
			if tf.family != f && tf.re.MatchString(text) {
				add(SeverityWarning, "task", name, lineOf(text, tf.re), "its %s part uses %s's tools, which %s doesn't have", f, FamilyLabel(tf.family), FamilyLabel(f))
				break
			}
		}
	}
	if base, err := t.ForOS(OS{}); err == nil && base.hasCommand() {
		lintTask(name, base, once("as written for other distributions: "))
	}
}

// lintChecks warns about the tasks with no check and those with no verify, on any distribution
// they have a part for. Each is one finding however many tasks it is about, so a file full of
// them doesn't bury the rest.
func (c *Config) lintChecks() []Finding {
	var noCheck, noVerify []string
	for _, name := range slices.Sorted(maps.Keys(c.Tasks)) {
		runs := c.Tasks[name].AsRun()
		if slices.ContainsFunc(runs, func(t Task) bool {
			return (t.hasCommand() || len(t.copies()) > 0) && strings.TrimSpace(t.Check) == "" && !t.CheckCopies
		}) {
			noCheck = append(noCheck, name)
		}
		if slices.ContainsFunc(runs, func(t Task) bool { return t.hasCommand() && strings.TrimSpace(t.Verify) == "" }) {
			noVerify = append(noVerify, name)
		}
	}
	var out []Finding
	warn := func(names []string, one, many, why string) {
		switch len(names) {
		case 0:
		case 1:
			out = append(out, Finding{Severity: SeverityWarning, Kind: "task", Name: names[0], Message: one + why})
		default:
			out = append(out, Finding{Severity: SeverityWarning, Kind: "file", Name: "tasks", Message: fmt.Sprintf("%d %s%s", len(names), many, why), Tasks: names})
		}
	}
	warn(noCheck, "has no check, so it runs", "tasks have no check, so they run",
		` every time and gorun can't tell if the work is already done. Add a check that exits 0 when there is nothing to do, check_copies = true for copied files, or check = "false" if running every time is what you want`)
	warn(noVerify, "has no verify, so nothing", "tasks have no verify, so nothing",
		` confirms the change took. Add a verify that fails when it didn't, or verify = "true" if the command failing is enough to tell`)
	return out
}

// LintHasErrors reports whether any finding is an error.
func LintHasErrors(findings []Finding) bool {
	return slices.ContainsFunc(findings, func(f Finding) bool { return f.Severity == SeverityError })
}

// usedTasks are the tasks something runs: a server's pipeline, a schedule, and everything they
// depend on or a bundle pulls in.
func (c *Config) usedTasks() map[string]bool {
	used := map[string]bool{}
	mark := func(refs ...string) {
		names, err := c.ExpandTaskRefs(refs...)
		if err != nil {
			return
		}
		for _, n := range names {
			used[n] = true
		}
	}
	if pipes, err := c.ServersPipeline(); err == nil {
		for _, s := range pipes {
			for _, t := range s.Tasks {
				used[t.Name] = true
			}
		}
	}
	for _, s := range c.Schedules {
		if s.Target != "" {
			mark(s.Target)
			used[s.Target] = true
		}
	}
	for _, t := range c.Tasks {
		for _, d := range t.DependsOn {
			used[d] = true
		}
	}
	return used
}

func lintTask(name string, t Task, add addFinding) {
	command := t.Cmd
	if t.Rerun == "" && command != "" && !t.Local {
		add(SeverityInfo, "task", name, "", `doesn't say if it is safe to run again: set rerun = "safe" or "unsafe"`)
	}
	if t.Rerun == RerunUnsafe && t.Retries > 0 && !t.RetryUnsafe {
		add(SeverityWarning, "task", name, "", `retries is set, but rerun = "unsafe" tasks never retry without retry_unsafe = true`)
	}
	if command != "" && !t.Sudo && !t.Local && needsRoot.MatchString(command) && !strings.Contains(command, "sudo") {
		add(SeverityWarning, "task", name, lineOf(command, needsRoot), "runs a command that needs root (apt-get, systemctl, ufw and the like) but sudo isn't set: it fails unless the SSH user is root")
	}
	if tool := asksForYes(command); tool != "" {
		add(SeverityError, "task", name, lineOf(command, aptNoYes), "runs %s without -y, so it waits for an answer nobody gives and hangs until the timeout", tool)
	}
	if pacmanAsks.MatchString(command) && !asksNothing(command, "--noconfirm") {
		add(SeverityError, "task", name, lineOf(command, pacmanAsks), "runs pacman -S without --noconfirm, so it waits for an answer nobody gives and hangs until the timeout")
	}
	if curlToShell.MatchString(command) {
		add(SeverityWarning, "task", name, lineOf(command, curlToShell), "pipes a download into a shell, so each run executes whatever that URL serves then, unchecked: a changed or tampered script, or one cut off mid-download, runs too (as root with sudo). Download it to a file, check its sha256sum, then run it; pin a version if the site offers one")
	}
	if t.CmdFile != "" {
		if _, err := os.Stat(t.CmdFile); err != nil {
			add(SeverityError, "task", name, "", "cmd_file %s can't be read: %v", t.CmdFile, err)
		}
	}
	for _, cp := range t.copies() {
		if cp.Src != "" {
			if _, err := os.Stat(cp.Src); err != nil {
				add(SeverityError, "task", name, "", "copy source %s can't be read: %v", cp.Src, err)
			}
		}
		if cp.Owner != "" && !t.Sudo {
			add(SeverityWarning, "task", name, "", "copy sets owner %s but sudo isn't set: chown needs root", cp.Owner)
		}
	}
}

func (c *Config) lintServers(add addFinding) {
	seen := map[string]string{}
	pipes, _ := c.ServersPipeline()
	for _, s := range c.Servers {
		if s.IsLocal() {
			if IsRemoteHost(s.Hostname) {
				add(SeverityWarning, "server", s.Name, "", "has a hostname but no ssh settings, so gorun takes it for this machine and runs only local = true tasks there: %s", addSSHTable(s.Name))
			}
			continue
		}
		host := cmp.Or(s.Hostname, s.Name)
		key := fmt.Sprintf("%s:%d:%s", host, s.SSH.Port, s.SSH.User)
		if other, dup := seen[key]; dup {
			add(SeverityWarning, "server", s.Name, "", "is the same host and user as %s, so its tasks run there twice", other)
		}
		seen[key] = s.Name
		if s.SSH.User == "" && s.SSH.ConfigFile == "" && s.SSH.Config == "" && c.SSH.ConfigFile == "" {
			add(SeverityInfo, "server", s.Name, "", "has no username, so gorun logs in as the User ~/.ssh/config has for it, or as who gorun runs as")
		}
		if s.SSH.Password != "" && passwordRef(s.SSH.Password) == "" {
			add(SeverityError, "server", s.Name, "", "has a password written in the Gorunfile: use an identityfile (an SSH key) instead, or save the password as a secret and write its name, such as password = \"$SSH_PASSWORD\"")
		}
		if key := s.SSH.Identityfile; key != "" {
			path := expandHome(key)
			info, err := os.Stat(path)
			switch {
			case err != nil:
				add(SeverityError, "server", s.Name, "", "identityfile %s can't be read: %v", key, err)
			case info.Mode().Perm()&0o077 != 0:
				add(SeverityError, "server", s.Name, "", "identityfile %s is readable by others (mode %04o): run chmod 600 %s", key, info.Mode().Perm(), key)
			}
		}
		if p, ok := pipes[s.Name]; ok && len(p.Tasks) == 0 {
			add(SeverityWarning, "server", s.Name, "", "has no tasks to run")
		}
	}
}

// lintSecrets finds values that look like secrets written into the file, and $NAMEs that nothing
// fills in. Secrets belong in the saved secrets, or gorun's environment.
func (c *Config) lintSecrets(add addFinding) {
	check := func(kind, name, owner string, env map[string]string) { // owner starts the message
		for _, k := range slices.Sorted(maps.Keys(env)) {
			v := env[k]
			if !secretKey.MatchString(k) || v == "" || strings.HasPrefix(v, "$") || strings.Contains(v, "{{") {
				continue
			}
			add(SeverityError, kind, name, "", "%s sets %s to a value in the file: secrets never go in a Gorunfile. Save it with gorun secret set %s (or on the Secrets page) and write \"$%s\" here", owner, k, strings.ToUpper(k), strings.ToUpper(k))
		}
	}
	check("file", "envvars", "the global envvars", c.EnvVars)
	for _, n := range slices.Sorted(maps.Keys(c.Tasks)) {
		check("task", n, "its envvars", c.Tasks[n].EnvVars)
	}
	for _, n := range slices.Sorted(maps.Keys(c.Groups)) {
		check("group", n, "its envvars", c.Groups[n].EnvVars)
	}
	for _, s := range c.Servers {
		check("server", s.Name, "its envvars", s.EnvVars)
	}
	if c.Secrets == nil {
		return // the saved secrets aren't at hand, so nothing can be said to be missing
	}
	for _, ref := range c.SecretRefs() {
		if _, set := os.LookupEnv(ref.Name); set {
			continue
		}
		by := strings.Join(ref.UsedBy, ", ")
		switch _, saved, err := c.Secrets(strings.ToUpper(ref.Name)); {
		case err != nil:
			add(SeverityError, "secret", ref.Name, "", "used by %s, can't be read: %v", by, err)
		case !saved:
			add(SeverityWarning, "secret", ref.Name, "", "used by %s, isn't saved, or set in gorun's environment, so it is empty when a task runs: gorun secret set %s, or add it on the Secrets page", by, strings.ToUpper(ref.Name))
		}
	}
}

// asksNothing reports whether command has one of the flags that stop a package manager asking.
func asksNothing(command string, flags ...string) bool {
	return slices.ContainsFunc(flags, func(f string) bool { return strings.Contains(command, f) })
}

// asksForYes returns the package manager that command runs in a way that asks before changing
// anything, or "". apt-get update never asks; dnf update does.
func asksForYes(command string) string {
	if asksNothing(command, "-y", "--yes", "--assume-yes") {
		return ""
	}
	for _, m := range aptNoYes.FindAllStringSubmatch(command, -1) {
		if strings.HasPrefix(m[2], "apt") && m[4] == "update" {
			continue
		}
		return m[2]
	}
	return ""
}

// lineOf is the first line of command that re matches, trimmed, so a finding can show it.
func lineOf(command string, re *regexp.Regexp) string {
	for l := range strings.Lines(command) {
		if re.MatchString(l) {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

// toolFamilies are the package managers and firewall or init tools a command can name, by the
// family they belong to. Tools shared by every family, such as systemctl, are left out.
var toolFamilies = []struct {
	re     *regexp.Regexp
	family string
}{
	{regexp.MustCompile(`(^|[\s;&|(])(apt-get|apt|dpkg|ufw)\s`), FamilyDebian},
	{regexp.MustCompile(`(^|[\s;&|(])(dnf|yum|rpm|firewall-cmd)\s`), FamilyRedHat},
	{regexp.MustCompile(`(^|[\s;&|(])(apk|rc-service|rc-update)\s`), FamilyAlpine},
	{regexp.MustCompile(`(^|[\s;&|(])pacman\s`), FamilyArch},
}

// lintFamilies warns when a server tagged with one distribution family runs a task that uses
// another family's tools, such as apt-get on a server tagged redhat. The tags come from
// gorun init, or from the server's groups.
func (c *Config) lintFamilies(add addFinding) {
	pipes, err := c.ServersPipeline()
	if err != nil {
		return
	}
	for _, s := range c.Servers {
		family, ok := DistroFamily(s.Distro)
		if !ok {
			family, ok = familyTag(s.Tags)
		}
		if !ok {
			continue
		}
		reported := map[string]bool{}
		for _, t := range pipes[s.Name].Tasks {
			if t.HasVariants() {
				var err error
				if t, err = t.ForOS(OS{ID: family, Family: family}); err != nil {
					add(SeverityWarning, "server", s.Name, "", "runs %s, but task %s has no command for it: add [tasks.%s.%s] or a cmd for every distribution", FamilyLabel(family), t.Name, t.Name, family)
					continue
				}
			}
			text := strings.Join([]string{t.Cmd, t.Check, t.Verify}, "\n")
			for _, tf := range toolFamilies {
				if tf.family == family || reported[tf.family] || !tf.re.MatchString(text) {
					continue
				}
				reported[tf.family] = true
				add(SeverityWarning, "server", s.Name, lineOf(text, tf.re), "runs %s, but task %s uses %s's tools: that task fails here, so give it a [tasks.%s.%s] part or move the server", FamilyLabel(family), t.Name, FamilyLabel(tf.family), t.Name, family)
			}
		}
	}
}

// familyTag returns the one distribution family among tags. It is false when there is none, or
// more than one, since then gorun can't tell which tools the server has.
func familyTag(tags []string) (string, bool) {
	var found string
	for _, tag := range tags {
		if !slices.Contains(Families, tag) {
			continue
		}
		if found != "" && found != tag {
			return "", false
		}
		found = tag
	}
	return found, found != ""
}
