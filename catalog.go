package gorun

import (
	"embed"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
)

//go:embed catalog/*.toml
var catalogFS embed.FS

// CatalogParam is a value a catalog entry asks for, such as the package to install.
type CatalogParam struct {
	Name    string `toml:"name"`
	Help    string `toml:"help"`
	Default string `toml:"default"`
}

// CatalogEntry is a ready-made group of tasks for Linux servers, such as installing Docker. Tasks
// is Gorunfile TOML where <<name>> marks each Param's place.
type CatalogEntry struct {
	ID          string         `toml:"id"`
	Title       string         `toml:"title"`
	Description string         `toml:"description"`
	Distros     []string       `toml:"distros"` // distributions its commands are written for
	Params      []CatalogParam `toml:"params"`
	Tasks       string         `toml:"tasks"`
}

var (
	catalogOnce    sync.Once
	catalogEntries []CatalogEntry
	catalogErr     error
)

// Catalog returns the built-in task catalog, sorted by id. An entry that doesn't load is a bug
// in gorun, found by its test, so this never fails for a release.
func Catalog() []CatalogEntry {
	catalogOnce.Do(func() { catalogEntries, catalogErr = loadCatalog() })
	return slices.Clone(catalogEntries)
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
		if _, err := toml.Decode(string(data), &e); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b CatalogEntry) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// paramValue is what a catalog value may hold: no spaces, quotes or shell characters, since it
// is written into commands.
var paramValue = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+=-]*$`)

// Render fills in the entry's Tasks with values (a Param left out uses its default) and returns
// the Gorunfile TOML. It checks that every value is safe to put into a command and that the
// result is valid TOML with at least one task.
func (e CatalogEntry) Render(values map[string]string) (string, error) {
	text := e.Tasks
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
	var doc struct {
		Tasks map[string]toml.Primitive `toml:"tasks"`
	}
	if _, err := toml.Decode(text, &doc); err != nil {
		return "", fmt.Errorf("%s: %w", e.ID, err)
	}
	if len(doc.Tasks) == 0 {
		return "", fmt.Errorf("%s has no tasks", e.ID)
	}
	return text, nil
}

// TaskNames returns the names of the tasks Render writes for values.
func (e CatalogEntry) TaskNames(values map[string]string) ([]string, error) {
	text, err := e.Render(values)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Tasks map[string]toml.Primitive `toml:"tasks"`
	}
	if _, err := toml.Decode(text, &doc); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(doc.Tasks))
	for n := range doc.Tasks {
		names = append(names, n)
	}
	slices.Sort(names)
	return names, nil
}

// AddCatalog saves catalog entries' tasks into file, as the tasks page does for a task you
// write: only those tables are added, so the rest of the file is kept as it is. A task that
// is defined already is an error and nothing is saved. It returns the names added. file must
// be one of c.Files, and c is not changed: load the file again to see the tasks.
func (c *Config) AddCatalog(file string, entries ...InitEntry) ([]string, error) {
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
		text, err := entry.Render(e.Params)
		if err != nil {
			return nil, err
		}
		var doc struct {
			Tasks map[string]map[string]any `toml:"tasks"`
		}
		if _, err := toml.Decode(text, &doc); err != nil {
			return nil, fmt.Errorf("%s: %w", e.ID, err)
		}
		for _, name := range slices.Sorted(maps.Keys(doc.Tasks)) {
			if _, dup := c.Tasks[name]; dup || slices.Contains(names, name) {
				return nil, fmt.Errorf("a task named %s exists already: give %s another name", name, e.ID)
			}
			names = append(names, name)
			changes = append(changes, Change{Kind: "task", Name: name, File: file, Body: doc.Tasks[name]})
		}
	}
	if err := SaveChanges(changes); err != nil {
		return nil, err
	}
	return names, nil
}
