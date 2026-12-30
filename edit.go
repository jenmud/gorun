package gorun

import (
	"bytes"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/jenmud/gorun/internal/atomicfile"
)

// Change is one edit to a Gorunfile. An add writes Body as a new table in File. A remove
// deletes the entity from File, where it is defined.
type Change struct {
	Kind   string // "task", "bundle", "group", "host" or "schedule"
	Name   string
	File   string
	Remove bool
	Body   map[string]any
	// Text is the entity's tables as written, headers and comments included. When set it is
	// saved instead of Body, so a task keeps the order and comments a person gave it.
	Text string
}

// kindTable is the table path each kind is written under.
var kindTable = map[string][]string{
	"task":   {"tasks"},
	"bundle": {"bundles"},
	"group":  {"server_groups"},
	"host":   {"servers", "hosts"},
	// schedules are an array of [[schedule]] tables, each named by its name key; see addEntity
	"schedule": {"schedule"},
}

// KindSchedule is the Change kind for a [[schedule]] table.
const KindSchedule = "schedule"

// section is one table in a file: its header line and the lines that belong to it.
type section struct {
	start  int      // first line, including comment lines directly above the header
	header int      // the header line
	end    int      // first line after the section
	path   []string // the dotted header, split into keys
}

// headerLine matches a [table] or [[array of tables]] header. Array headers end sections too,
// so a schedule's lines never belong to the table above it.
var headerLine = regexp.MustCompile(`^\s*\[\[?[^\[\]]+\]\]?\s*$`)

// scheduleName matches the name key of a schedule table, quoted either way.
var scheduleName = regexp.MustCompile(`^\s*name\s*=\s*["']([^"']*)["']\s*$`)

// SaveChanges applies changes to the files they name. Only the tables being changed are
// rewritten, so comments and layout elsewhere in each file are kept.
func SaveChanges(changes []Change) error {
	var files []string
	byFile := map[string][]Change{}
	for _, ch := range changes {
		if _, ok := byFile[ch.File]; !ok {
			files = append(files, ch.File)
		}
		byFile[ch.File] = append(byFile[ch.File], ch)
	}

	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("save %s: %w", file, err)
		}
		text, err := EditText(string(data), byFile[file])
		if err != nil {
			return fmt.Errorf("save %s: %w", file, err)
		}
		if err := atomicfile.Write(file, []byte(text)); err != nil {
			return fmt.Errorf("save %s: %w", file, err)
		}
	}
	return nil
}

// EditText applies changes to the text of one Gorunfile, as SaveChanges does to a file, for a
// Gorunfile that isn't kept as a file. The changes' File isn't used.
func EditText(text string, changes []Change) (string, error) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var err error
	for _, ch := range changes {
		if ch.Remove {
			lines = removeEntity(lines, ch)
			continue
		}
		if lines, err = addEntity(lines, ch); err != nil {
			return "", err
		}
	}
	return strings.Join(lines, "\n") + "\n", nil
}

// removeEntity deletes the entity's tables from the lines. A host can also be an inline
// key in a shared [servers.hosts] table, which is removed line by line.
func removeEntity(lines []string, ch Change) []string {
	base := kindTable[ch.Kind]
	drop := make([]bool, len(lines))
	for _, s := range parseSections(lines) {
		if defines(lines, s, ch) {
			for i := s.start; i < s.end; i++ {
				drop[i] = true
			}
		}
		if ch.Kind == "host" && slices.Equal(s.path, base) {
			key := regexp.MustCompile(`^\s*("?)` + regexp.QuoteMeta(ch.Name) + `("?)\s*=`)
			for i := s.header + 1; i < s.end; i++ {
				if key.MatchString(lines[i]) {
					drop[i] = true
				}
			}
		}
	}
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		if !drop[i] {
			out = append(out, line)
		}
	}
	return out
}

// defines reports whether s is a table of the entity ch names: its own table or one below it,
// or for a schedule, the [[schedule]] with its name.
func defines(lines []string, s section, ch Change) bool {
	base := kindTable[ch.Kind]
	if ch.Kind == KindSchedule {
		return slices.Equal(s.path, base) && sectionName(lines, s) == ch.Name
	}
	return hasPrefix(s.path, append(slices.Clone(base), ch.Name))
}

// addEntity appends the entity as its own table, after a blank line.
func addEntity(lines []string, ch Change) ([]string, error) {
	for _, s := range parseSections(lines) {
		if defines(lines, s, ch) {
			return nil, fmt.Errorf("%s %q is already defined in this file", ch.Kind, ch.Name)
		}
	}

	var block []string
	var err error
	if ch.Text != "" {
		block = strings.Split(strings.TrimSpace(ch.Text), "\n")
	} else if ch.Kind == KindSchedule {
		block, err = encodeSchedule(ch.Name, ch.Body)
	} else {
		block, err = encodeTable(kindTable[ch.Kind], ch.Name, ch.Body)
	}
	if err != nil {
		return nil, err
	}
	if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
		lines = append(lines, "")
	}
	return append(lines, block...), nil
}

// taskTexts splits Gorunfile text into each task's own tables, as written. A task whose tables
// can't be told apart by their lines, such as an inline one or one with a command line that looks
// like a table's header, is left out.
func taskTexts(text string) map[string]string {
	lines := strings.Split(text, "\n")
	out := map[string]string{}
	for _, s := range parseSections(lines) {
		if len(s.path) >= 2 && s.path[0] == "tasks" {
			out[s.path[1]] += strings.Join(lines[s.start:s.end], "\n") + "\n"
		}
	}
	tasks, _ := catalogTasks(text)
	for name, part := range out {
		if got, err := catalogTasks(part); err != nil || len(got) != 1 || !reflect.DeepEqual(got[name], tasks[name]) {
			delete(out, name)
		}
	}
	return out
}

// TaskChanges returns a change that adds each task in text, Gorunfile TOML, to file as written.
func TaskChanges(text, file string) ([]Change, error) {
	tasks, err := catalogTasks(text)
	if err != nil {
		return nil, err
	}
	var typed struct {
		Tasks map[string]Task `toml:"tasks"`
	}
	if _, err := toml.Decode(text, &typed); err != nil {
		return nil, err
	}
	for _, name := range sortedKeys(typed.Tasks) {
		t := typed.Tasks[name]
		t.Name = name
		if err := t.validateKeys(); err != nil {
			return nil, err
		}
	}
	if err := missingCopies(tasks, file); err != nil {
		return nil, err
	}
	texts := taskTexts(text)
	var out []Change
	for _, name := range sortedKeys(tasks) {
		out = append(out, Change{Kind: "task", Name: name, File: file, Body: tasks[name], Text: texts[name]})
	}
	return out, nil
}

// encodeSchedule renders a [[schedule]] table, with its name key first so the table reads
// the way a person would write it.
func encodeSchedule(name string, body map[string]any) ([]string, error) {
	fields := make(map[string]any, len(body))
	for k, v := range body {
		if k != "name" {
			fields[k] = v
		}
	}
	var buf bytes.Buffer
	enc := toml.NewEncoder(&buf)
	enc.Indent = ""
	if err := enc.Encode(fields); err != nil {
		return nil, fmt.Errorf("encode schedule %s: %w", name, err)
	}
	out := []string{"[[schedule]]", fmt.Sprintf("name = %q", name)}
	if rest := strings.TrimRight(buf.String(), "\n"); rest != "" {
		out = append(out, strings.Split(rest, "\n")...)
	}
	return out, nil
}

// sectionName returns the name key inside a table's lines, or "" when there is none.
func sectionName(lines []string, s section) string {
	for i := s.header + 1; i < s.end; i++ {
		if m := scheduleName.FindStringSubmatch(lines[i]); m != nil {
			return m[1]
		}
	}
	return ""
}

// encodeTable renders body, a map or a struct, as the TOML tables base.name,
// base.name.<sub-table>..., with the parent headers that the encoder adds left out.
func encodeTable(base []string, name string, body any) ([]string, error) {
	var nest any = map[string]any{name: body}
	for i := len(base) - 1; i >= 0; i-- {
		nest = map[string]any{base[i]: nest}
	}

	var buf bytes.Buffer
	enc := toml.NewEncoder(&buf)
	enc.Indent = ""
	if err := enc.Encode(nest); err != nil {
		return nil, fmt.Errorf("encode %s: %w", name, err)
	}

	var out []string
	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		if s, ok := headerPath(line); ok && len(s) <= len(base) {
			continue
		}
		out = append(out, line)
	}
	return out, nil
}

// parseSections finds every table header and the lines that belong to each table. Comment
// lines directly above a header belong to that table.
func parseSections(lines []string) []section {
	var secs []section
	for i, line := range lines {
		path, ok := headerPath(line)
		if !ok {
			continue
		}
		start := i
		prevEnd := 0
		if len(secs) > 0 {
			prevEnd = secs[len(secs)-1].header + 1
		}
		for start > prevEnd && strings.HasPrefix(strings.TrimSpace(lines[start-1]), "#") {
			start--
		}
		if len(secs) > 0 {
			secs[len(secs)-1].end = start
		}
		secs = append(secs, section{start: start, end: len(lines), path: path, header: i})
	}
	return secs
}

// headerPath returns the keys of a [table] header line.
func headerPath(line string) ([]string, bool) {
	if !headerLine.MatchString(line) {
		return nil, false
	}
	inner := strings.TrimSpace(line)
	if strings.HasPrefix(inner, "[[") {
		inner = strings.TrimSuffix(strings.TrimPrefix(inner, "[["), "]]")
	} else {
		inner = strings.TrimSuffix(strings.TrimPrefix(inner, "["), "]")
	}

	var keys []string
	var cur strings.Builder
	quoted := false
	for _, r := range inner {
		switch {
		case r == '"':
			quoted = !quoted
		case r == '.' && !quoted:
			keys = append(keys, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	return append(keys, strings.TrimSpace(cur.String())), true
}

// hasPrefix reports whether path starts with prefix.
func hasPrefix(path, prefix []string) bool {
	return len(path) >= len(prefix) && slices.Equal(path[:len(prefix)], prefix)
}
