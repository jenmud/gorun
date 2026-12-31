package gorun

import (
	"bytes"
	"cmp"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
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
	Name string `toml:"name"`
	Help string `toml:"help"`
	// Default is used when no value is given. It may take an earlier param's value, as
	// <<pkg>>. A param without one has to be given.
	Default string `toml:"default"`
	Example string `toml:"example"` // what to show when there is no default to show
	Kind    string `toml:"kind"`    // what the value must be; see paramKinds
}

// CatalogEntry is a ready-made group of tasks for Linux servers, such as installing Docker.
// Variants holds its Gorunfile TOML for each family, or under "any" for every family, where
// <<name>> marks each Param's place. The same entry writes tasks of the same names for every
// family, so a Gorunfile can switch distribution.
type CatalogEntry struct {
	ID string `toml:"id"`
	// Starter is the entry's place among the starters, from 1: the everyday tasks, such as
	// installing a package, offered when you write a task of your own. 0 is not a starter.
	Starter     int    `toml:"starter"`
	Title       string `toml:"title"`
	Description string `toml:"description"`
	// Keywords are words and phrases a request for these tasks holds, in order, with up to two
	// other words between them, so the assistant can be shown the entry as a worked example
	// (CatalogMatch). An entry without any is never shown: its values, such as a user's name or a
	// path, can't be read from a request.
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

// Catalog returns the built-in task catalog: the starters in order, then the rest by id. An entry that doesn't load is a bug
// in gorun, found by its test, so it is left out rather than failing every caller.
func Catalog() []CatalogEntry {
	catalogOnce.Do(func() { catalogEntries, _ = loadCatalog() })
	return slices.Clone(catalogEntries)
}

// CatalogFor returns the catalog entries that have tasks for family.
func CatalogFor(family string) []CatalogEntry {
	return slices.DeleteFunc(Catalog(), func(e CatalogEntry) bool { return !e.Supports(family) })
}

// Starters returns the catalog's starters: the few everyday tasks, such as installing a package or
// adding a user, to begin a task of your own from.
func Starters() []CatalogEntry {
	return slices.DeleteFunc(Catalog(), func(e CatalogEntry) bool { return e.Starter == 0 })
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
	slices.SortFunc(out, func(a, b CatalogEntry) int {
		// the starters come first, and 0, no starter, after them all
		return cmp.Or(cmp.Compare(uint(a.Starter-1), uint(b.Starter-1)), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

// paramKind is what a param's value must look like, and how to say so. No kind allows spaces,
// quotes or shell characters, since values are written into commands.
type paramKind struct {
	re   *regexp.Regexp
	want string
}

var paramKinds = map[string]paramKind{
	"":     {regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+=-]*$`), "use letters, digits and . _ : / @ + = - only"},
	"name": {regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]*$`), "use letters, digits, - and _ only"},
	"user": {regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`), "use lower case letters, digits, - and _, starting with a letter"},
	"mode": {regexp.MustCompile(`^[0-7]{3,4}$`), "use three or four digits from 0 to 7, such as 644"},
	"path": {regexp.MustCompile(`^[A-Za-z0-9._/][A-Za-z0-9._/@+=-]*$`), "use a path with letters, digits and . _ / @ + = - only"},
	"file": {regexp.MustCompile(`^/([A-Za-z0-9._@+=-]+/)*[A-Za-z0-9._@+=-]+$`), "use a whole path, such as /etc/app/app.conf, with letters, digits and . _ / @ + = - only"},
}

// kind is what p's value must be. A task's name is a table's name, whatever p says.
func (p CatalogParam) kind() paramKind {
	if p.Name == "name" {
		return paramKinds["name"]
	}
	return paramKinds[p.Kind]
}

var notInName = regexp.MustCompile(`[^A-Za-z0-9_]+`)

// fill is the value of every param: the one given, or its default. A default task name made from
// a path uses its last part, and - for what a name can't hold: copy-app-conf.
func (e CatalogEntry) fill(values map[string]string) (map[string]string, error) {
	for name := range values {
		if !slices.ContainsFunc(e.Params, func(p CatalogParam) bool { return p.Name == name }) {
			return nil, fmt.Errorf("%s has no %s to set", e.ID, name)
		}
	}
	out := make(map[string]string, len(e.Params))
	for _, p := range e.Params {
		v := values[p.Name]
		if v == "" {
			v = p.Default
			for _, before := range e.Params {
				from := out[before.Name]
				if p.Name == "name" {
					from = strings.Trim(notInName.ReplaceAllString(path.Base(from), "-"), "-")
				}
				v = strings.ReplaceAll(v, "<<"+before.Name+">>", from)
			}
		}
		if v == "" {
			return nil, fmt.Errorf("%s needs %s: %s", e.ID, p.Name, p.Help)
		}
		if k := p.kind(); !k.re.MatchString(v) {
			return nil, fmt.Errorf("%s: %q isn't a usable %s: %s", e.ID, v, p.Name, k.want)
		}
		out[p.Name] = v
	}
	return out, nil
}

// Examples is a value for each param that has to be given, to show what the entry writes.
func (e CatalogEntry) Examples() map[string]string {
	out := map[string]string{}
	for _, p := range e.Params {
		if p.Default == "" {
			out[p.Name] = p.Example
		}
	}
	return out
}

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
	filled, err := e.fill(values)
	if err != nil {
		return "", err
	}
	for name, v := range filled {
		text = strings.ReplaceAll(text, "<<"+name+">>", v)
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
	names := sortedKeys(perFamily[families[0]])
	for _, f := range families[1:] {
		if got := sortedKeys(perFamily[f]); !slices.Equal(got, names) {
			return "", fmt.Errorf("%s writes tasks %v for %s but %v for %s: every family must write the same tasks", e.ID, names, families[0], got, f)
		}
	}

	var out []string
	for _, name := range names {
		settings := map[string]map[string]any{}
		for _, f := range families {
			settings[f] = perFamily[f][name]
		}
		body, tables := splitShared(families, settings)
		lines, err := encodeTask([]string{"tasks", name}, body)
		if err != nil {
			return "", fmt.Errorf("%s: %w", e.ID, err)
		}
		out = append(out, strings.Join(lines, "\n"))
		for _, f := range families {
			if t, ok := tables[f]; ok {
				lines, err := encodeTask([]string{"tasks", name, f}, t)
				if err != nil {
					return "", fmt.Errorf("%s: %w", e.ID, err)
				}
				out = append(out, strings.Join(lines, "\n"))
			}
		}
	}
	return strings.Join(out, "\n\n") + "\n", nil
}

// splitShared splits one task's settings, by family, into those written once on the task and a
// table for each family that needs its own. When most families have the same setting, that one is
// written on the task and only the others get a table.
func splitShared(families []string, settings map[string]map[string]any) (body map[string]any, tables map[string]map[string]any) {
	body, tables = map[string]any{}, map[string]map[string]any{}
	for k, v := range settings[families[0]] {
		if !variantKeys[k] {
			body[k] = v
		}
	}
	for k := range variantKeys {
		// a setting some family lacks goes in each family's own table: there is no unsetting it
		everywhere := len(families) == len(Families)
		for _, f := range families {
			_, ok := settings[f][k]
			everywhere = everywhere && ok
		}
		if everywhere {
			for _, f := range families {
				same := 0
				for _, other := range families {
					if reflect.DeepEqual(settings[f][k], settings[other][k]) {
						same++
					}
				}
				if same > len(families)/2 {
					body[k] = settings[f][k]
				}
			}
		}
		for _, f := range families {
			v, ok := settings[f][k]
			if !ok || reflect.DeepEqual(v, body[k]) {
				continue
			}
			if tables[f] == nil {
				tables[f] = map[string]any{}
			}
			tables[f][k] = v
		}
	}
	return body, tables
}

// taskKeys is the order a person reads a task in: what it is, then its check, command and verify.
var taskKeys = []string{"description", "depends_on", "check_copies", "check", "cmd", "verify"}

// encodeTask writes a task, or its part for a distribution, as a person would: its settings in
// taskKeys' order, then the rest, then its tables, with commands in quotes that need no escapes.
func encodeTask(table []string, body map[string]any) ([]string, error) {
	keys := sortedKeys(body)
	place := func(k string) int {
		if i := slices.Index(taskKeys, k); i >= 0 {
			return i
		}
		return len(taskKeys)
	}
	slices.SortStableFunc(keys, func(a, b string) int { return cmp.Compare(place(a), place(b)) })
	out := []string{"[" + strings.Join(table, ".") + "]"}
	var tables []string
	for _, k := range keys {
		switch v := body[k].(type) {
		case map[string]any, []map[string]any:
			lines, err := encodeTable(table, k, v)
			if err != nil {
				return nil, err
			}
			tables = append(append(tables, ""), lines...)
			continue
		case string:
			if strings.ContainsAny(v, `"\\`) && !strings.ContainsAny(v, "'\n\r\t") {
				out = append(out, k+" = '"+v+"'")
				continue
			}
		}
		var buf bytes.Buffer
		if err := toml.NewEncoder(&buf).Encode(map[string]any{k: body[k]}); err != nil {
			return nil, fmt.Errorf("encode %s: %w", k, err)
		}
		out = append(out, strings.TrimSpace(buf.String()))
	}
	return append(out, tables...), nil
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
	return sortedKeys(tasks), nil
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
		added, err := TaskChanges(text, file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.ID, err)
		}
		for _, ch := range added {
			if _, dup := c.Tasks[ch.Name]; dup || slices.Contains(names, ch.Name) {
				return nil, fmt.Errorf("a task named %s exists already: give %s another name", ch.Name, e.ID)
			}
			names = append(names, ch.Name)
		}
		changes = append(changes, added...)
	}
	if err := SaveChanges(changes); err != nil {
		return nil, err
	}
	return names, nil
}

// missingCopies reports a file that tasks, to be saved in file, copy and that isn't there: the
// Gorunfile wouldn't load with it. A stored Gorunfile's own files are looked for when it is saved.
func missingCopies(tasks map[string]map[string]any, file string) error {
	if _, stored := StoredName(file); stored {
		return nil
	}
	for _, name := range sortedKeys(tasks) {
		copies, _ := tasks[name]["copy"].([]map[string]any)
		for _, c := range copies {
			src, _ := c["src"].(string)
			if src != "" && !filepath.IsAbs(src) {
				src = filepath.Join(filepath.Dir(file), src)
			}
			if missing(src) {
				return fmt.Errorf("task %s copies %s, which isn't there: make the file first", name, src)
			}
		}
	}
	return nil
}

// DistroFamily returns the one family all its SSH servers run, as far as gorun knows without
// asking them: from their tags, as gorun init writes them, their distro setting, or their OS.
func (c *Config) DistroFamily() (string, bool) {
	var tags []string
	for _, s := range c.Servers {
		tags = append(tags, s.Tags...)
	}
	if family, ok := familyTag(tags); ok {
		return family, true
	}
	var found string
	for _, s := range c.Servers {
		if s.IsLocal() {
			continue
		}
		o, ok := ServerDistro(s)
		if !ok || o.Family == "" || found != "" && found != o.Family {
			return "", false
		}
		found = o.Family
	}
	return found, found != ""
}
