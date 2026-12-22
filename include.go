package gorun

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// storedPrefix starts the path of a Gorunfile kept by the host, and an include of one; see
// Config.Stored.
const storedPrefix = "stored::"

// StoredPath is the path of the Gorunfile called name that the host keeps, as LoadFile takes it
// and Config.Path, Config.Files and Change.File hold it.
func StoredPath(name string) string { return storedPrefix + name }

// StoredName returns the name in a path made by StoredPath, and whether it is one.
func StoredName(path string) (string, bool) {
	name, ok := strings.CutPrefix(path, storedPrefix)
	return name, ok && name != ""
}

// storedText reads the Gorunfile called name through c.Stored.
func (c *Config) storedText(name string) (string, error) {
	if c.Stored == nil {
		return "", fmt.Errorf("%s is a Gorunfile kept by gorun web, so it only loads there", StoredPath(name))
	}
	return c.Stored(name)
}

// rootOnlyKeys can only be set in the root Gorunfile, so an included file can't change
// settings that apply to the whole run.
var rootOnlyKeys = [][]string{
	{"title"}, {"log_level"}, {"max_parallel"}, {"max_task_parallel"}, {"ssh"}, {"servers", "tasks"}, {"raw"},
}

// pendingHost is a server read from a file, composed once every file has been merged.
type pendingHost struct {
	server   Server
	ownTasks bool
}

// loader reads the root Gorunfile and the files it includes into one Config. Named entries
// are merged across files and a name defined twice is an error, so file order never changes
// a value.
type loader struct {
	cfg          *Config
	dir          string            // directory of the root Gorunfile, for display paths
	defaultTasks []string          // [servers] tasks, from the root file only
	hosts        []pendingHost     // in read order: the root file first, then includes in order
	owners       map[string]string // "kind name" -> the file that defined it
	loaded       map[string]bool   // files already merged, so each is read once
	stack        []string          // files being read, to catch include cycles
	git          *gitIncludes      // git includes and their lock file, once the first is seen
	stored       map[string]bool   // files read through a stored:: include
}

// gitAllowedKeys are what a file from a git include may define: shared tasks and bundles. Servers,
// groups, schedules and global envvars or vars would change where, when or how your commands run.
var gitAllowedKeys = map[string]bool{"tasks": true, "bundles": true, "include": true}

// newLoader returns a loader that fills c.
func newLoader(c *Config) *loader {
	return &loader{cfg: c, owners: map[string]string{}, loaded: map[string]bool{}, stored: map[string]bool{}}
}

// load reads the root file from r and every file it includes, then validates the result.
// path is the root file's absolute path, or empty when r has no file behind it.
func (l *loader) load(r io.Reader, path string) error {
	if path != "" {
		if _, stored := StoredName(path); !stored {
			l.dir = filepath.Dir(path)
		}
		l.loaded[path] = true
		l.stack = append(l.stack, path)
		l.cfg.Path = path
		l.cfg.Files = []string{path}
	}
	if err := l.read(r, path, true); err != nil {
		return fmt.Errorf("error with loading config: %w", err)
	}
	return l.finish()
}

// read decodes one file, merges it into the config and then reads the files it includes.
func (l *loader) read(r io.Reader, path string, root bool) error {
	f := configFile{}
	if root {
		f.Config = *l.cfg
	}

	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	md, err := toml.Decode(string(data), &f)
	if err != nil {
		return err
	}
	tag(&f, path)
	if name, ok := StoredName(path); ok && l.cfg.StoredDir != nil {
		dir, err := l.cfg.StoredDir(name)
		if err != nil {
			return fmt.Errorf("the files kept with %s: %w", name, err)
		}
		if dir != "" {
			inDir(f.Tasks, dir)
		}
	}

	// catch typos, which would otherwise be silently ignored
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		var keys []toml.Key
		for _, key := range undecoded {
			if isVarsNestedKey(key) {
				continue
			}
			if msg := removedKey(key); msg != "" {
				return fmt.Errorf("%s: %s", key.String(), msg)
			}
			keys = append(keys, key)
		}
		if err := unknownKeysError(string(data), keys); err != nil {
			return err
		}
	}

	checkout := l.git.within(path)
	if l.stored[path] {
		// a stored Gorunfile runs its own servers and schedules; only its tasks and bundles are shared
		shared := configFile{Include: f.Include}
		shared.Tasks, shared.Bundles = f.Tasks, f.Bundles
		f = shared
		if err := l.claim(f, path); err != nil {
			return err
		}
		l.merge(f)
		return l.readIncludes(f, path, "")
	}
	if checkout != "" {
		for _, key := range md.Keys() {
			if len(key) > 0 && !gitAllowedKeys[key[0]] {
				return fmt.Errorf("a file from a git include can define only tasks and bundles, not %s", key[0])
			}
		}
		// a library's relative paths (cmd_file, copy sources) are relative to its repository
		lib := Config{Tasks: f.Tasks}
		lib.ResolvePaths(checkout)
	}

	if root {
		*l.cfg = f.Config
		l.defaultTasks = f.Servers.Tasks
	} else {
		for _, key := range rootOnlyKeys {
			if md.IsDefined(key...) {
				return fmt.Errorf("%s can only be set in the root Gorunfile", strings.Join(key, "."))
			}
		}
	}

	if err := l.claim(f, path); err != nil {
		return err
	}
	if !root {
		l.merge(f)
	}
	l.collectHosts(f, &md)
	return l.readIncludes(f, path, checkout)
}

// readIncludes reads the files f includes. path is f's file and checkout the git checkout it is
// in, if any.
func (l *loader) readIncludes(f configFile, path, checkout string) error {
	if len(f.Include) > 0 && path == "" {
		return fmt.Errorf("include needs a file: use LoadFile, not Load")
	}
	for _, pattern := range f.Include {
		files, err := l.includeFiles(path, checkout, pattern)
		if err != nil {
			return err
		}
		for _, file := range files {
			if err := l.readFile(file); err != nil {
				return err
			}
		}
	}
	return nil
}

// includeFiles lists the files an include pattern names in the file at path. A git include is
// fetched at its pinned commit; a local pattern in a file from a git include must stay inside that
// repository's checkout.
func (l *loader) includeFiles(path, checkout, pattern string) ([]string, error) {
	if _, ok := StoredName(pattern); ok {
		if l.cfg.Stored == nil {
			return nil, fmt.Errorf("include %q names a Gorunfile kept by gorun web, so it only loads there", pattern)
		}
		l.stored[pattern] = true
		return []string{pattern}, nil
	}
	if _, ok := StoredName(path); ok {
		// it has no folder for a relative path to start from, nor one for a git lock file
		return nil, fmt.Errorf("include %q: a Gorunfile kept by gorun web can include only others kept there, as stored::<name>", pattern)
	}
	if isGitInclude(pattern) {
		if l.git == nil {
			g, err := newGitIncludes(l.cfg.Path, l.cfg.UpdateIncludes)
			if err != nil {
				return nil, err
			}
			l.git = g
		}
		return l.git.files(pattern)
	}
	inside := func(p string) bool {
		return p == checkout || strings.HasPrefix(p, checkout+string(filepath.Separator))
	}
	if checkout != "" && (filepath.IsAbs(pattern) || !inside(filepath.Join(filepath.Dir(path), pattern))) {
		return nil, fmt.Errorf("include %q reaches outside its git repository", pattern)
	}
	files, err := expandInclude(filepath.Dir(path), pattern)
	if err != nil || checkout == "" {
		return files, err
	}
	for _, file := range files {
		real, err := filepath.EvalSymlinks(file)
		if err != nil {
			return nil, err
		}
		if !inside(real) { // a symlink in the repository pointing out of it
			return nil, fmt.Errorf("include %q reaches outside its git repository", pattern)
		}
	}
	return files, nil
}

// readFile reads one included file, unless it is already loaded or would make a cycle.
func (l *loader) readFile(file string) error {
	open := func(real string) (io.ReadCloser, error) { return os.Open(real) }
	real, err := file, error(nil)
	if name, ok := StoredName(file); ok {
		open = func(string) (io.ReadCloser, error) {
			text, err := l.cfg.storedText(name)
			return io.NopCloser(strings.NewReader(text)), err
		}
	} else if real, err = filepath.EvalSymlinks(file); err != nil {
		return fmt.Errorf("include %s: %w", l.rel(file), err)
	}
	if slices.Contains(l.stack, real) {
		chain := []string{}
		for _, p := range append(l.stack, real) {
			chain = append(chain, l.rel(p))
		}
		return fmt.Errorf("include cycle: %s", strings.Join(chain, " -> "))
	}
	if l.loaded[real] {
		return nil
	}
	l.loaded[real] = true

	fh, err := open(real)
	if err != nil {
		return fmt.Errorf("include %s: %w", l.rel(file), err)
	}
	defer func() { _ = fh.Close() }()

	l.stack = append(l.stack, real)
	defer func() { l.stack = l.stack[:len(l.stack)-1] }()
	l.cfg.Files = append(l.cfg.Files, real)

	if err := l.read(fh, real, false); err != nil {
		return fmt.Errorf("%s: %w", l.rel(file), err)
	}
	return nil
}

// tag records in each named entity the file that defines it.
func tag(f *configFile, path string) {
	for name, t := range f.Tasks {
		t.Source = path
		f.Tasks[name] = t
	}
	for name, b := range f.Bundles {
		b.Source = path
		f.Bundles[name] = b
	}
	for name, g := range f.Groups {
		g.Source = path
		f.Groups[name] = g
	}
	for i := range f.Schedules {
		f.Schedules[i].Source = path
	}
	for name, s := range f.Servers.Hosts {
		s.Source = path
		f.Servers.Hosts[name] = s
	}
}

// claim records which file defines each name, and rejects a name a second file defines.
func (l *loader) claim(f configFile, path string) error {
	source := l.rel(path)
	if path == "" {
		source = "Gorunfile"
	}
	groups := []struct {
		kind  string
		names []string
	}{
		{"task", keysOf(f.Tasks)},
		{"bundle", keysOf(f.Bundles)},
		{"server_group", keysOf(f.Groups)},
		{"schedule", scheduleNames(f.Schedules)},
		{"host", keysOf(f.Servers.Hosts)},
		{"envvar", keysOf(f.EnvVars)},
		{"var", keysOf(f.Vars)},
	}
	for _, g := range groups {
		for _, name := range g.names {
			id := g.kind + " " + name
			if owner, ok := l.owners[id]; ok {
				return fmt.Errorf("duplicate %s %q: defined in %s and %s", g.kind, name, owner, source)
			}
			l.owners[id] = source
		}
	}
	return nil
}

// merge adds an included file's named entries to the config. claim has already checked
// that none of them is defined elsewhere.
func (l *loader) merge(f configFile) {
	c := l.cfg
	putAll(&c.Tasks, f.Tasks)
	putAll(&c.Bundles, f.Bundles)
	putAll(&c.Groups, f.Groups)
	c.Schedules = append(c.Schedules, f.Schedules...)
	putAll(&c.EnvVars, f.EnvVars)
	putAll(&c.Vars, f.Vars)
}

// collectHosts keeps the file's servers in the order the file lists them.
func (l *loader) collectHosts(f configFile, md *toml.MetaData) {
	for _, key := range md.Keys() {
		if len(key) != 3 || key[0] != "servers" || key[1] != "hosts" {
			continue
		}
		server := f.Servers.Hosts[key[2]]
		server.Name = key[2]
		l.hosts = append(l.hosts, pendingHost{
			server:   server,
			ownTasks: md.IsDefined("servers", "hosts", key[2], "tasks"),
		})
	}
}

// finish names and validates the merged library, then composes every server.
func (l *loader) finish() error {
	c := l.cfg

	if c.MaxParallel < 0 {
		return fmt.Errorf("error with loading config: max_parallel must not be negative")
	}

	// tasks, bundles, groups and servers are named by their table keys
	for name, task := range c.Tasks {
		task.Name = name
		c.Tasks[name] = task
	}
	for name, bundle := range c.Bundles {
		bundle.Name = name
		c.Bundles[name] = bundle
	}
	for name, group := range c.Groups {
		group.Name = name
		c.Groups[name] = group
	}

	if l.git != nil {
		c.Includes = l.git.sources
	}
	if err := c.validateLibrary(); err != nil {
		return fmt.Errorf("error with loading config: %w", err)
	}

	// only a file that loads is worth pinning
	if l.git != nil {
		if err := l.git.writeLock(); err != nil {
			return fmt.Errorf("error with loading config: %w", err)
		}
	}

	c.Servers = nil
	for _, h := range l.hosts {
		server := h.server
		if err := c.composeServer(&server, l.defaultTasks, h.ownTasks); err != nil {
			return fmt.Errorf("error with loading config: server %q: %w", server.Name, err)
		}
		if _, ok := DistroFamily(server.Distro); server.Distro != "" && !ok {
			return fmt.Errorf("error with loading config: server %q: distro %q isn't a distribution gorun knows: use one of %s, or a distribution such as ubuntu or rocky", server.Name, server.Distro, strings.Join(Families, ", "))
		}
		c.Servers = append(c.Servers, server)
	}
	return nil
}

// rel shortens path to be relative to the root Gorunfile's directory, for error messages.
func (l *loader) rel(path string) string {
	if l.dir == "" || path == "" {
		return path
	}
	if r, err := filepath.Rel(l.dir, path); err == nil {
		return r
	}
	return path
}

// expandInclude returns the files an include pattern names, sorted. A relative pattern is
// relative to dir, the directory of the file that includes it. A pattern that matches nothing
// is an error, so a typo can't silently drop servers.
func expandInclude(dir, pattern string) ([]string, error) {
	p := pattern
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	matches, err := filepath.Glob(p)
	if err != nil {
		return nil, fmt.Errorf("include %q: %w", pattern, err)
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("include %q matches no files", pattern)
	}
	sort.Strings(matches)
	return matches, nil
}

// keysOf returns the keys of m, in no particular order.
func keysOf[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// putAll copies src into *dst, creating the map if needed.
func putAll[V any](dst *map[string]V, src map[string]V) {
	if len(src) == 0 {
		return
	}
	if *dst == nil {
		*dst = make(map[string]V, len(src))
	}
	for k, v := range src {
		(*dst)[k] = v
	}
}

// removedKeys are the _template keys v0.20 removed, when every setting became a template, and
// what to write instead.
var removedKeys = map[string]string{
	"cmd_template":      "write cmd",
	"cmd_template_file": "write cmd_file",
	"check_template":    "write check",
	"verify_template":   "write verify",
	"envvars_template":  "write envvars",
	"dst_template":      "write dst",
	"src_template":      "write src, with render = true to fill the file in",
	"src_tmpl":          "write src, with render = true to fill the file in",
}

// removedKey explains a key gorun no longer reads, or returns "" for any other key.
func removedKey(key toml.Key) string {
	if len(key) == 0 {
		return ""
	}
	// [tasks.<name>.ubuntu]: variants are per family, so point at the family's table
	if len(key) >= 3 && key[0] == "tasks" {
		if family, ok := DistroFamily(key[2]); ok && family != key[2] {
			return fmt.Sprintf("task variants are per distribution family: write [tasks.%s.%s], which covers %s", key[1], family, FamilyLabel(family))
		}
	}
	last := key[len(key)-1]
	instead, ok := removedKeys[last]
	if !ok && last == "template" && len(key) >= 2 && slices.Contains([]string{"copy", "copies", "upload", "files"}, key[len(key)-2]) {
		instead, ok = removedKeys["src_template"], true
	}
	if !ok {
		return ""
	}
	return "removed in v0.20: every setting is a template now, so " + instead + " (and raw = true for text to keep exactly as written)"
}
