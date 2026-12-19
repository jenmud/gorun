package gorun

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// familyTools are each family's package commands, as the assistant is told to use them.
var familyTools = map[string]string{
	FamilyDebian: "apt-get install -y, checked with dpkg -s",
	FamilyRedHat: "dnf install -y, checked with rpm -q",
	FamilyAlpine: "apk add, checked with apk info -e, and rc-service for services",
	FamilyArch:   "pacman -S --noconfirm --needed, checked with pacman -Q",
}

// ServerDistro returns the distribution s runs as far as gorun knows without connecting to it:
// its distro setting, which a run goes by, else its OS when a run or gorun doctor read it and the
// caller filled it in, else a family tag as gorun init writes. It is false when nothing says.
func ServerDistro(s Server) (OS, bool) {
	if f, ok := DistroFamily(s.Distro); ok {
		if s.OS.Family == f {
			return s.OS, true // the name read from the server, which agrees
		}
		return OS{ID: s.Distro, Family: f}, true
	}
	if s.OS.ID != "" || s.OS.Family != "" || s.OS.Name != "" {
		return s.OS, true
	}
	if f, ok := familyTag(s.Tags); ok {
		return OS{ID: f, Family: f}, true
	}
	return OS{}, false
}

// DescribeOS names a distribution for the assistant, with the family its task parts use, such
// as "Ubuntu 24.04.1 LTS (family debian)".
func DescribeOS(o OS) string {
	switch {
	case o.Family == "":
		return o.String() + " (no family gorun knows)"
	case o.Name == "" && (o.ID == "" || o.ID == o.Family):
		return "family " + o.Family + " (" + FamilyLabel(o.Family) + ")"
	}
	return o.String() + " (family " + o.Family + ")"
}

// serverFamilies returns cfg's servers by the family they run, for the servers whose family
// gorun knows, in the order of Families.
func serverFamilies(cfg *Config) (families []string, servers map[string][]string) {
	servers = map[string][]string{}
	if cfg == nil {
		return nil, servers
	}
	for _, s := range cfg.Servers {
		if o, ok := ServerDistro(s); ok && o.Family != "" {
			servers[o.Family] = append(servers[o.Family], s.Name)
		}
	}
	for _, f := range Families {
		if len(servers[f]) > 0 {
			families = append(families, f)
		}
	}
	return families, servers
}

// UnknownDistros names cfg's servers whose distribution family gorun doesn't know: no distro
// setting, no family tag, and no OS read from them.
func UnknownDistros(cfg *Config) []string {
	if cfg == nil {
		return nil
	}
	var names []string
	for _, s := range cfg.Servers {
		if o, ok := ServerDistro(s); !ok || o.Family == "" {
			names = append(names, s.Name)
		}
	}
	return names
}

// nameList joins up to six names, with how many more there are.
func nameList(names []string) string {
	if len(names) > 6 {
		return strings.Join(names[:6], ", ") + fmt.Sprintf(" and %d more", len(names)-6)
	}
	return strings.Join(names, ", ")
}

// DistroNote tells a model which distributions cfg's servers run, so the tasks it writes use
// their tools: one family's commands when they all run one family, or a part per family when
// they run several. It names the servers whose distribution gorun can't tell; when it knows
// none, TaskFormat's Ubuntu and Debian commands are the default. It is empty for no servers.
func DistroNote(cfg *Config) string {
	families, servers := serverFamilies(cfg)
	unknown := ""
	if names := UnknownDistros(cfg); len(names) > 0 {
		unknown = fmt.Sprintf(" gorun can't tell which distribution %s %s.", nameList(names), plural(len(names), "runs", "run"))
	}
	switch len(families) {
	case 0:
		if unknown == "" {
			return ""
		}
		return "\n" + strings.TrimSpace(unknown) + " Write commands for Ubuntu and Debian.\n"
	case 1:
		f := families[0]
		return fmt.Sprintf("\nThe servers whose distribution gorun knows all run %s: write that family's commands (%s) as the task's own cmd, check and verify, with no per-distribution parts.%s\n",
			FamilyLabel(f), familyTools[f], unknown)
	}
	var b strings.Builder
	b.WriteString("\nThe servers run more than one distribution family: ")
	for i, f := range families {
		if i > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "%s (%s) on %s", f, FamilyLabel(f), nameList(servers[f]))
	}
	fmt.Fprintf(&b, ". When a task's commands differ between them, such as installing a package, give it a [tasks.<name>.<family>] part for each of %s, as shown above; keep what they share, such as a service command, on the task itself.%s\n",
		strings.Join(families, " and "), unknown)
	return b.String()
}

// CheckDistros reports a task in text, as ExtractTasks returns it, that uses the wrong
// distribution's tools: a part for one family calling another family's package manager, such
// as apt-get in [tasks.<name>.redhat], or a task's own command using the tools of a family that
// none of cfg's servers runs, when gorun knows what they run. Local tasks are left alone.
func CheckDistros(text string, cfg *Config) error {
	var file struct {
		Tasks map[string]Task `toml:"tasks"`
	}
	if _, err := toml.Decode(text, &file); err != nil {
		return nil // checkTasks reports it
	}
	known, _ := serverFamilies(cfg)
	for _, name := range sortedKeys(file.Tasks) {
		task := file.Tasks[name]
		task.Name = name
		if task.Local {
			continue
		}
		for _, v := range task.AsRun() {
			text := strings.Join([]string{v.Cmd, v.Check, v.Verify}, "\n")
			for _, tf := range toolFamilies {
				if !tf.re.MatchString(text) {
					continue
				}
				tool := strings.Fields(strings.TrimSpace(tf.re.FindString(text)))[0]
				tool = strings.TrimLeft(tool, ";&|(")
				switch {
				case v.Variant != "" && tf.family != v.Variant:
					return fmt.Errorf("task %s's %s part uses %s, a tool of %s: a %s part runs on %s servers, so use their tools (%s)",
						name, v.Variant, tool, FamilyLabel(tf.family), v.Variant, FamilyLabel(v.Variant), familyTools[v.Variant])
				case v.Variant == "" && len(known) > 0 && !slices.Contains(known, tf.family):
					return fmt.Errorf("task %s uses %s, a tool of %s, but no server here runs %s: they run %s, so use %s or give the task a [tasks.%s.<family>] part for each",
						name, tool, FamilyLabel(tf.family), FamilyLabel(tf.family), familyNames(known), toolsOf(known), name)
				}
			}
		}
	}
	return nil
}

func familyNames(families []string) string {
	names := make([]string, len(families))
	for i, f := range families {
		names[i] = FamilyLabel(f) + " (family " + f + ")"
	}
	return strings.Join(names, " and ")
}

func toolsOf(families []string) string {
	tools := make([]string, len(families))
	for i, f := range families {
		tools[i] = familyTools[f]
	}
	return strings.Join(tools, "; ")
}
