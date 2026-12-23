package gorun

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

// OS is the distribution a server runs, as its /etc/os-release says. Run reads it once per
// server, and only when one of the server's tasks has distribution variants or uses .OS in a
// template, so other Gorunfiles run as they always have.
type OS struct {
	ID      string   // os-release ID, such as ubuntu, rocky or alpine
	Version string   // VERSION_ID, such as 24.04
	Like    []string // ID_LIKE
	Name    string   // PRETTY_NAME, such as "Ubuntu 24.04.1 LTS"
	Family  string   // debian, redhat, alpine or arch; "" when gorun has no family for it
}

// String names the distribution for messages.
func (o OS) String() string {
	switch {
	case o.Name != "":
		return o.Name
	case o.Version != "":
		return o.ID + " " + o.Version
	}
	return cmp.Or(o.ID, "this distribution")
}

// TaskVariant is a task's settings for one distribution family, written as
// [tasks.<name>.debian], .redhat, .alpine or .arch. Each setting it gives replaces the task's
// own; envvars and vars are merged into the task's, the variant's winning.
type TaskVariant struct {
	Cmd     string            `toml:"cmd,omitempty"`
	CmdFile string            `toml:"cmd_file,omitempty"`
	Check   string            `toml:"check,omitempty"`
	Verify  string            `toml:"verify,omitempty"`
	Shell   string            `toml:"shell,omitempty"`
	Sudo    *bool             `toml:"sudo,omitempty"`
	Timeout time.Duration     `toml:"timeout,omitzero"`
	Copy    []Copy            `toml:"copy,omitempty"`
	EnvVars map[string]string `toml:"envvars,omitempty"`
	Vars    map[string]any    `toml:"vars,omitempty"`
}

// variant returns the task's settings for family, or nil.
func (t Task) variant(family string) *TaskVariant {
	switch family {
	case FamilyDebian:
		return t.Debian
	case FamilyRedHat:
		return t.RedHat
	case FamilyAlpine:
		return t.Alpine
	case FamilyArch:
		return t.Arch
	}
	return nil
}

// VariantFamilies returns the families the task has its own settings for, in the order of
// Families.
func (t Task) VariantFamilies() []string {
	var out []string
	for _, f := range Families {
		if t.variant(f) != nil {
			out = append(out, f)
		}
	}
	return out
}

// HasVariants reports whether the task has settings for any distribution family.
func (t Task) HasVariants() bool {
	return len(t.VariantFamilies()) > 0
}

// NeedsOS reports whether the task can only be filled in once gorun knows the server's
// distribution: it has variants, or one of its templates uses .OS.
func (t Task) NeedsOS() bool {
	if t.HasVariants() {
		return true
	}
	if !t.templated() {
		return false
	}
	texts := []string{t.Cmd, t.Check, t.Verify}
	for _, v := range t.EnvVars {
		texts = append(texts, v)
	}
	for _, c := range t.copies() {
		texts = append(texts, c.Dst, c.Dir, c.Content)
	}
	if t.CmdFile != "" {
		if data, err := os.ReadFile(t.CmdFile); err == nil {
			texts = append(texts, string(data))
		}
	}
	for _, text := range texts {
		if strings.Contains(text, "{{") && strings.Contains(text, ".OS") {
			return true
		}
	}
	return false
}

// ForOS returns the task for a server running sys: its variant for sys's family laid over its
// own settings. A task with variants but none for this family, and no command or copy of its
// own, can't run there, and the error says so. The result has no variants left, and Variant
// names the family whose settings it took.
func (t Task) ForOS(sys OS) (Task, error) {
	families := t.VariantFamilies()
	v := t.variant(sys.Family)
	t.Debian, t.RedHat, t.Alpine, t.Arch = nil, nil, nil, nil
	t.Variant = ""
	if v != nil {
		t.Variant = sys.Family
		t.Cmd, t.CmdFile = orBoth(v.Cmd, v.CmdFile, t.Cmd, t.CmdFile)
		t.Check = cmp.Or(v.Check, t.Check)
		t.Verify = cmp.Or(v.Verify, t.Verify)
		t.Shell = cmp.Or(v.Shell, t.Shell)
		if v.Sudo != nil {
			t.Sudo = *v.Sudo
		}
		if v.Timeout != 0 {
			t.Timeout = v.Timeout
		}
		if len(v.Copy) > 0 {
			t.Copy, t.Copies, t.Upload, t.Files = v.Copy, nil, nil, nil
		}
		t.EnvVars = mergeMaps(t.EnvVars, v.EnvVars)
		t.Vars = mergeMaps(t.Vars, v.Vars)
	}
	if len(families) > 0 && v == nil && !t.hasCommand() && len(t.copies()) == 0 {
		return t, fmt.Errorf("task %s has no command for %s: it has one for %s; add [tasks.%s.%s] or a cmd for every distribution",
			t.Name, sys, familyList(families), t.Name, cmp.Or(sys.Family, "<family>"))
	}
	return t, nil
}

// PerDistribution describes one of the task's settings as each distribution runs it, read with
// setting: one line per family it has a part for, such as "Ubuntu, Debian: apt-get install -y
// nginx", then what other distributions run. Empty values are left out. A task without parts
// gives its own value.
func (t Task) PerDistribution(setting func(Task) string) string {
	if !t.HasVariants() {
		return setting(t)
	}
	var lines []string
	for _, v := range t.AsRun() {
		value := setting(v)
		if value == "" {
			continue
		}
		label := "other distributions"
		if v.Variant != "" {
			label = FamilyLabel(v.Variant)
		}
		lines = append(lines, label+": "+value)
	}
	return strings.Join(lines, "\n")
}

// AsRun returns the task as servers run it: one for each family it has a part for (Variant
// names it), and its own settings when it has a command or copy of its own for the others.
func (t Task) AsRun() []Task {
	if !t.HasVariants() {
		return []Task{t}
	}
	var out []Task
	for _, f := range t.VariantFamilies() {
		v, _ := t.ForOS(OS{Family: f})
		out = append(out, v)
	}
	if base, err := t.ForOS(OS{}); err == nil && (base.hasCommand() || len(base.copies()) > 0) {
		out = append(out, base)
	}
	return out
}

// orBoth picks the variant's command source when it gives one, so a variant's cmd_file
// replaces the task's cmd and the other way round.
func orBoth(cmd, file, baseCmd, baseFile string) (string, string) {
	if cmd != "" || file != "" {
		return cmd, file
	}
	return baseCmd, baseFile
}

// mergeMaps returns base with over's keys set, as a new map; base is shared by every server.
func mergeMaps[V any](base, over map[string]V) map[string]V {
	if len(over) == 0 {
		return base
	}
	out := make(map[string]V, len(base)+len(over))
	maps.Copy(out, base)
	maps.Copy(out, over)
	return out
}

// RanOn describes where a task ran, from a task event's OS and Variant: the distribution and
// which of the task's parts ran, such as "Rocky Linux 9.4 · its RHEL, Rocky, Alma, Fedora part".
// It is empty when the run didn't read the server's distribution.
func RanOn(os, variant string) string {
	switch {
	case os == "" && variant == "":
		return ""
	case variant == "":
		return os + " · its own settings, with no part for it"
	}
	return strings.TrimPrefix(os+" · its "+FamilyLabel(variant)+" part", " · ")
}

// osReleaseCommand prints the os-release fields gorun reads, separated by |.
const osReleaseCommand = `. /etc/os-release && echo "$PRETTY_NAME|$ID|$ID_LIKE|$VERSION_ID"`

// readOS reads a server's distribution with run.
func readOS(ctx context.Context, run probe) (OS, error) {
	out, code, err := run(ctx, osReleaseCommand)
	if err != nil || code != 0 {
		return OS{}, fmt.Errorf("can't read /etc/os-release: %s", probeFailure(out, code, err))
	}
	return parseOS(out), nil
}

// ReadServerOS connects to s, or runs on this machine for a local server, and reads which
// distribution it runs from its /etc/os-release. It ignores s.Distro and changes nothing on the
// server; each step is bounded by the same timeout Doctor uses.
func ReadServerOS(ctx context.Context, s Server) (OS, error) {
	if s.IsLocal() {
		return readOS(ctx, runLocalProbe)
	}
	cctx, cancel := context.WithTimeout(ctx, probeTimeout)
	client, err := NewSSHClient(cctx, s)
	cancel()
	if err != nil {
		return OS{}, err
	}
	defer func() { _ = closeSSHClient(client) }()
	return readOS(ctx, probeFor(client))
}

// unknownDistro is the error for a distro setting that names no distribution gorun knows.
func unknownDistro(distro string) error {
	return fmt.Errorf("distro %q isn't a distribution gorun knows: use one of %s, or a distribution such as ubuntu or rocky", distro, strings.Join(Families, ", "))
}

// parseOS reads osReleaseCommand's output.
func parseOS(out string) OS {
	parts := strings.SplitN(strings.TrimSpace(out), "|", 4)
	for len(parts) < 4 {
		parts = append(parts, "")
	}
	sys := OS{Name: parts[0], ID: parts[1], Like: strings.Fields(parts[2]), Version: parts[3]}
	sys.Family, _ = DistroFamily(sys.ID, sys.Like...)
	return sys
}

// serverOS returns the distribution server runs: its distro setting when it has one, or else
// what run reads from its /etc/os-release.
func serverOS(ctx context.Context, server Server, run probe) (OS, error) {
	if server.Distro != "" {
		family, ok := DistroFamily(server.Distro)
		if !ok {
			return OS{}, unknownDistro(server.Distro)
		}
		return OS{ID: server.Distro, Family: family}, nil
	}
	sys, err := readOS(ctx, run)
	if err != nil {
		return OS{}, fmt.Errorf("can't tell which distribution %s runs (%w): set distro on the server, such as distro = \"ubuntu\"", server.Name, err)
	}
	return sys, nil
}

// fillInOS fills in the server's tasks that wait on its distribution (see Task.NeedsOS),
// reading the distribution with run first. prepare finishes each task as plan does.
func fillInOS(ctx context.Context, server *Server, run probe, prepare func(*Server, Task) (Task, error)) error {
	if !hasOSTasks(server.Tasks) {
		return nil
	}
	sys, err := serverOS(ctx, *server, run)
	if err != nil {
		return err
	}
	server.OS = sys
	for i, t := range server.Tasks {
		if !t.NeedsOS() {
			continue
		}
		if t, err = t.ForOS(sys); err != nil {
			return err
		}
		if t, err = prepare(server, t); err != nil {
			return err
		}
		server.Tasks[i] = t
	}
	return nil
}

func hasOSTasks(tasks []Task) bool {
	return slices.ContainsFunc(tasks, Task.NeedsOS)
}
