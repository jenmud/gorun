package gorun

import (
	"embed"
	"fmt"
	"io/fs"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
)

//go:embed catalog/*.toml
var catalogFS embed.FS

// The distribution families the catalog writes tasks for. Each has its own package manager and,
// for Alpine, its own init system (OpenRC instead of systemd).
const (
	FamilyDebian = "debian" // Ubuntu, Debian: apt
	FamilyRedHat = "redhat" // RHEL, Rocky, AlmaLinux, Fedora, CentOS Stream: dnf
	FamilyAlpine = "alpine" // Alpine: apk and OpenRC
	FamilyArch   = "arch"   // Arch, Manjaro: pacman
)

// Families are the distribution families, in the order pages list them.
var Families = []string{FamilyDebian, FamilyRedHat, FamilyAlpine, FamilyArch}

// FamilyLabel names the distributions of a family.
func FamilyLabel(family string) string {
	switch family {
	case FamilyDebian:
		return "Ubuntu, Debian"
	case FamilyRedHat:
		return "RHEL, Rocky, Alma, Fedora"
	case FamilyAlpine:
		return "Alpine"
	case FamilyArch:
		return "Arch"
	}
	return family
}

// DistroFamily returns the family of a distribution: its /etc/os-release ID (ubuntu, rocky,
// alpine, ...), a family name, or a common spelling such as "rhel" or "red hat". likes are
// os-release's ID_LIKE words, tried when the ID itself isn't known.
func DistroFamily(id string, likes ...string) (string, bool) {
	for _, name := range append([]string{id}, likes...) {
		switch strings.ToLower(strings.ReplaceAll(strings.TrimSpace(name), " ", "")) {
		case "debian", "ubuntu", "linuxmint", "pop", "raspbian":
			return FamilyDebian, true
		case "redhat", "rhel", "rocky", "almalinux", "alma", "centos", "fedora", "ol", "oracle":
			return FamilyRedHat, true
		case "alpine":
			return FamilyAlpine, true
		case "arch", "archlinux", "manjaro", "endeavouros":
			return FamilyArch, true
		}
	}
	return "", false
}

// CatalogParam is a value a catalog entry asks for, such as the package to install.
type CatalogParam struct {
	Name    string `toml:"name"`
	Help    string `toml:"help"`
	Default string `toml:"default"`
}

// CatalogEntry is a ready-made group of tasks for Linux servers, such as installing Docker.
// Variants holds its Gorunfile TOML for each family, or under "any" for every family, where
// <<name>> marks each Param's place. The same entry writes tasks of the same names for every
// family, so a Gorunfile can switch distribution.
type CatalogEntry struct {
	ID          string `toml:"id"`
	Title       string `toml:"title"`
	Description string `toml:"description"`
	// Keywords are words and phrases a request for these tasks holds, in order, with up to two
	// other words between them, so the assistant can be shown the entry as a worked example
	// (CatalogMatch).
	Keywords []string          `toml:"keywords"`
	Params   []CatalogParam    `toml:"params"`
	Variants map[string]string `toml:"variants"`
}

// Families are the distribution families the entry has tasks for, in the order of Families.
func (e CatalogEntry) Families() []string {
	if _, ok := e.Variants["any"]; ok {
		return slices.Clone(Families)
	}
	var out []string
	for _, f := range Families {
		if _, ok := e.Variants[f]; ok {
			out = append(out, f)
		}
	}
	return out
}

// Supports reports whether the entry has tasks for family. Every entry has tasks for "", every
// distribution, though they may not cover them all.
func (e CatalogEntry) Supports(family string) bool {
	return family == "" || slices.Contains(e.Families(), family)
}

var (
	catalogOnce    sync.Once
	catalogEntries []CatalogEntry
)

// Catalog returns the built-in task catalog, sorted by id. An entry that doesn't load is a bug
// in gorun, found by its test, so it is left out rather than failing every caller.
func Catalog() []CatalogEntry {
	catalogOnce.Do(func() { catalogEntries, _ = loadCatalog() })
	return slices.Clone(catalogEntries)
}

// CatalogFor returns the catalog entries that have tasks for family.
func CatalogFor(family string) []CatalogEntry {
	return slices.DeleteFunc(Catalog(), func(e CatalogEntry) bool { return !e.Supports(family) })
}

// CatalogEntryByID returns the catalog entry with this id.
func CatalogEntryByID(id string) (CatalogEntry, bool) {
	for _, e := range Catalog() {
		if e.ID == id {
			return e, true
		}
	}
	return CatalogEntry{}, false
}

func loadCatalog() ([]CatalogEntry, error) {
	files, err := fs.Glob(catalogFS, "catalog/*.toml")
	if err != nil {
		return nil, err
	}
	var out []CatalogEntry
	for _, f := range files {
		data, err := catalogFS.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var e CatalogEntry
		meta, err := toml.Decode(string(data), &e)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if extra := meta.Undecoded(); len(extra) > 0 {
			return nil, fmt.Errorf("%s: unknown keys %v", f, extra)
		}
		for key := range e.Variants {
			if key != "any" && !slices.Contains(Families, key) {
				return nil, fmt.Errorf("%s: %q isn't a family: use %s or any", f, key, strings.Join(Families, ", "))
			}
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b CatalogEntry) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// paramValue is what a catalog value may hold: no spaces, quotes or shell characters, since it
// is written into commands.
var paramValue = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+=-]*$`)

// Render fills in the entry's tasks for family with values (a Param left out uses its default)
// and returns the Gorunfile TOML. It checks that every value is safe to put into a command and
// that the result is valid TOML with at least one task. Family "" writes the tasks for every
// distribution: each task once, with a [tasks.<name>.<family>] table for each family the entry
// has, so gorun runs the right one on each server.
func (e CatalogEntry) Render(family string, values map[string]string) (string, error) {
	if family == "" {
		return e.renderAll(values)
	}
	text, ok := e.Variants[family]
	if !ok {
		text, ok = e.Variants["any"]
	}
	if !ok {
		return "", fmt.Errorf("%s has no tasks for %s; it has them for %s", e.ID, FamilyLabel(family), familyList(e.Families()))
	}
	for _, p := range e.Params {
		v, ok := values[p.Name]
		if !ok || v == "" {
			v = p.Default
		}
		if v == "" {
			return "", fmt.Errorf("%s needs %s: %s", e.ID, p.Name, p.Help)
		}
		if !paramValue.MatchString(v) {
			return "", fmt.Errorf("%s: %q isn't a usable %s: use letters, digits and . _ : / @ + = - only", e.ID, v, p.Name)
		}
		text = strings.ReplaceAll(text, "<<"+p.Name+">>", v)
	}
	for name := range values {
		if !slices.ContainsFunc(e.Params, func(p CatalogParam) bool { return p.Name == name }) {
			return "", fmt.Errorf("%s has no %s to set", e.ID, name)
		}
	}
	if i := strings.Index(text, "<<"); i >= 0 {
		return "", fmt.Errorf("%s: a value is missing near %q", e.ID, text[i:min(len(text), i+20)])
	}
	if _, err := catalogTasks(text); err != nil {
		return "", fmt.Errorf("%s: %w", e.ID, err)
	}
	return text, nil
}

// variantKeys are the task settings a family's table may hold (see TaskVariant).
var variantKeys = map[string]bool{"cmd": true, "cmd_file": true, "check": true, "verify": true, "shell": true,
	"sudo": true, "timeout": true, "copy": true, "envvars": true, "vars": true}

// renderAll writes the entry's tasks for every family it has. A setting every family shares is
// written once, on the task, but a command only when every family has the entry: a family
// without one must find no command to run rather than another family's.
func (e CatalogEntry) renderAll(values map[string]string) (string, error) {
	if _, ok := e.Variants["any"]; ok {
		return e.Render(FamilyDebian, values)
	}
	families := e.Families()
	perFamily := map[string]map[string]map[string]any{}
	for _, f := range families {
		text, err := e.Render(f, values)
		if err != nil {
			return "", err
		}
		if perFamily[f], err = catalogTasks(text); err != nil {
			return "", err
		}
	}
	first := perFamily[families[0]]
	names := slices.Sorted(maps.Keys(first))
	for _, f := range families[1:] {
		if got := slices.Sorted(maps.Keys(perFamily[f])); !slices.Equal(got, names) {
			return "", fmt.Errorf("%s writes tasks %v for %s but %v for %s: every family must write the same tasks", e.ID, names, families[0], got, f)
		}
	}

	var out []string
	for _, name := range names {
		body := map[string]any{}
		keys := map[string]bool{}
		for _, f := range families {
			for k := range perFamily[f][name] {
				keys[k] = true
			}
		}
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			if !variantKeys[k] {
				if v, ok := first[name][k]; ok {
					body[k] = v
				}
				continue
			}
			shared, v0 := len(families) == len(Families), first[name][k]
			for _, f := range families {
				v, ok := perFamily[f][name][k]
				shared = shared && ok && reflect.DeepEqual(v, v0)
			}
			if shared {
				body[k] = v0
				continue
			}
			for _, f := range families {
				if v, ok := perFamily[f][name][k]; ok {
					table, _ := body[f].(map[string]any)
					if table == nil {
						table = map[string]any{}
						body[f] = table
					}
					table[k] = v
				}
			}
		}
		// the task's own settings, then each family's table in the order of Families
		tables := map[string]any{}
		for _, f := range Families {
			if t, ok := body[f]; ok {
				tables[f] = t
				delete(body, f)
			}
		}
		lines, err := encodeTable([]string{"tasks"}, name, body)
		if err != nil {
			return "", fmt.Errorf("%s: %w", e.ID, err)
		}
		parts := []string{strings.Join(lines, "\n")}
		for _, f := range Families {
			if t, ok := tables[f]; ok {
				lines, err := encodeTable([]string{"tasks", name}, f, t)
				if err != nil {
					return "", fmt.Errorf("%s: %w", e.ID, err)
				}
				parts = append(parts, strings.Join(lines, "\n"))
			}
		}
		out = append(out, strings.Join(parts, "\n\n"))
	}
	return strings.Join(out, "\n\n") + "\n", nil
}

// TaskNames returns the names of the tasks Render writes for family and values.
func (e CatalogEntry) TaskNames(family string, values map[string]string) ([]string, error) {
	text, err := e.Render(family, values)
	if err != nil {
		return nil, err
	}
	tasks, err := catalogTasks(text)
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(tasks)), nil
}

// catalogTasks decodes the tasks of rendered catalog TOML.
func catalogTasks(text string) (map[string]map[string]any, error) {
	var doc struct {
		Tasks map[string]map[string]any `toml:"tasks"`
	}
	if _, err := toml.Decode(text, &doc); err != nil {
		return nil, err
	}
	if len(doc.Tasks) == 0 {
		return nil, fmt.Errorf("no tasks")
	}
	return doc.Tasks, nil
}

func familyList(families []string) string {
	labels := make([]string, len(families))
	for i, f := range families {
		labels[i] = FamilyLabel(f)
	}
	return strings.Join(labels, "; ")
}

// AddCatalog saves catalog entries' tasks for family into file, as the tasks page does for a
// task you write: only those tables are added, so the rest of the file is kept as it is. A task
// that is defined already is an error and nothing is saved. It returns the names added. file
// must be one of c.Files, and c is not changed: load the file again to see the tasks.
func (c *Config) AddCatalog(file, family string, entries ...InitEntry) ([]string, error) {
	if !slices.Contains(c.Files, file) {
		return nil, fmt.Errorf("%s isn't one of the files that make up this Gorunfile", file)
	}
	var names []string
	var changes []Change
	for _, e := range entries {
		entry, ok := CatalogEntryByID(e.ID)
		if !ok {
			return nil, fmt.Errorf("the catalog has no %q", e.ID)
		}
		text, err := entry.Render(family, e.Params)
		if err != nil {
			return nil, err
		}
		tasks, err := catalogTasks(text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.ID, err)
		}
		for _, name := range slices.Sorted(maps.Keys(tasks)) {
			if _, dup := c.Tasks[name]; dup || slices.Contains(names, name) {
				return nil, fmt.Errorf("a task named %s exists already: give %s another name", name, e.ID)
			}
			names = append(names, name)
			changes = append(changes, Change{Kind: "task", Name: name, File: file, Body: tasks[name]})
		}
	}
	if err := SaveChanges(changes); err != nil {
		return nil, err
	}
	return names, nil
}

// DistroFamily returns the family its servers' tags name, as gorun init tags them, when they
// all name the same one.
func (c *Config) DistroFamily() (string, bool) {
	found := ""
	for _, s := range c.Servers {
		for _, tag := range s.Tags {
			if !slices.Contains(Families, tag) {
				continue
			}
			if found != "" && found != tag {
				return "", false
			}
			found = tag
		}
	}
	return found, found != ""
}
