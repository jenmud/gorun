package gorun

import (
	"cmp"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// keyAliases are the names people reach for, from other tools or from memory, and the keys gorun
// has for them. One counts only in a table that has the key.
var keyAliases = map[string][]string{
	"needs":        {"depends_on"},
	"requires":     {"depends_on"},
	"deps":         {"depends_on"},
	"depends":      {"depends_on"},
	"dependencies": {"depends_on"},
	"after":        {"depends_on"},
	"command":      {"cmd"},
	"run":          {"cmd", "tasks", "target"},
	"shell_cmd":    {"cmd"},
	"script":       {"cmd_file"},
	"become":       {"sudo"},
	"unless":       {"check"},
	"env":          {"envvars"},
	"environment":  {"envvars"},
	"variables":    {"vars"},
	"desc":         {"description"},
	"host":         {"hostname"},
	"address":      {"hostname"},
	"ip":           {"hostname"},
	"user":         {"username"},
	"key":          {"identityfile"},
	"private_key":  {"identityfile"},
	"key_file":     {"identityfile"},
	"source":       {"src"},
	"destination":  {"dst"},
	"groups":       {"server_groups"},
	"schedules":    {"schedule"},
	"task":         {"tasks", "target"},
	"tz":           {"timezone"},
}

// unknownKeysError says which keys of the Gorunfile text gorun doesn't know, the line each is on
// and the key it was likely meant to be. It is nil when keys is empty.
func unknownKeysError(text string, keys []toml.Key) error {
	var found []string
	var reported []toml.Key
	seen := map[string]int{}
	lines := keyLines(text)
	for _, key := range keys {
		// a table gorun doesn't know is one mistake, not one for every key in it
		if slices.ContainsFunc(reported, func(p toml.Key) bool { return len(p) < len(key) && hasPrefix(key, p) }) {
			continue
		}
		reported = append(reported, key)
		name := key.String()
		msg := name
		if line := lineOfKey(lines, key, seen[name]); line > 0 {
			msg += fmt.Sprintf(" on line %d", line)
		}
		seen[name]++
		if hint := keyHint(key); hint != "" {
			msg += " (" + hint + ")"
		}
		found = append(found, msg)
	}
	if len(found) == 0 {
		return nil
	}
	return fmt.Errorf("unknown keys: %s", strings.Join(found, ", "))
}

// keyHint suggests what an unknown key was meant to be, or returns "".
func keyHint(key toml.Key) string {
	table, last := key[:len(key)-1], key[len(key)-1]
	known := knownKeys(table)
	lower := strings.ToLower(last)
	for _, alias := range keyAliases[lower] {
		if slices.Contains(known, alias) {
			return fmt.Sprintf("did you mean %q?", alias)
		}
	}
	if near := closestName(lower, known); near != "" {
		return fmt.Sprintf("did you mean %q?", near)
	}
	if len(table) == 1 && table[0] == "servers" {
		return fmt.Sprintf("a server is written [servers.hosts.%s]", toml.Key{last})
	}
	return ""
}

// knownKeys are the keys the table at path takes, read from the types a Gorunfile decodes into.
func knownKeys(path toml.Key) []string {
	t := reflect.TypeFor[configFile]()
	for _, name := range path {
		switch t = elem(t); t.Kind() {
		case reflect.Map:
			t = t.Elem()
		case reflect.Struct:
			f, ok := tomlFields(t)[name]
			if !ok {
				return nil
			}
			t = f
		default:
			return nil
		}
	}
	if t = elem(t); t.Kind() != reflect.Struct {
		return nil
	}
	return sortedKeys(tomlFields(t))
}

// elem is the type t holds, when it is a pointer or a list.
func elem(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	return t
}

// tomlFields is the type of each field of the struct t, by its key.
func tomlFields(t reflect.Type) map[string]reflect.Type {
	fields := map[string]reflect.Type{}
	for _, f := range reflect.VisibleFields(t) {
		if name, _, _ := strings.Cut(f.Tag.Get("toml"), ","); name != "" && name != "-" {
			fields[name] = f.Type
		}
	}
	return fields
}

// keyLine is where a key, or a table's header, is written.
type keyLine struct {
	path   []string
	line   int // from 1
	header bool
}

var assignment = regexp.MustCompile(`^\s*((?:[A-Za-z0-9_-]+|"[^"]*"|'[^']*')(?:\s*\.\s*(?:[A-Za-z0-9_-]+|"[^"]*"|'[^']*'))*)\s*=\s*(.*)$`)

// keyLines finds the line of every key and table header in text, which the TOML decoder
// doesn't report. text has already been decoded, so it is valid TOML.
func keyLines(text string) []keyLine {
	var out []keyLine
	var table []string
	quote := "" // the end of the multi-line string the line is in
	for i, line := range strings.Split(text, "\n") {
		if quote != "" {
			if strings.Contains(line, quote) {
				quote = ""
			}
			continue
		}
		line = strings.TrimRight(line, "\r")
		if m := assignment.FindStringSubmatch(line); m != nil {
			out = append(out, keyLine{path: slices.Concat(table, splitKey(m[1])), line: i + 1})
			for _, q := range []string{`"""`, `'''`} {
				if rest, ok := strings.CutPrefix(m[2], q); ok && !strings.Contains(rest, q) {
					quote = q
				}
			}
			continue
		}
		header, _, _ := strings.Cut(line, "#")
		if path, ok := headerPath(header); ok {
			table = path
			out = append(out, keyLine{path: path, line: i + 1, header: true})
		}
	}
	return out
}

// splitKey splits a dotted key into its parts, without their quotes.
func splitKey(key string) []string {
	var parts []string
	for _, p := range keyPart.FindAllString(key, -1) {
		parts = append(parts, strings.Trim(p, `"'`))
	}
	return parts
}

var keyPart = regexp.MustCompile(`"[^"]*"|'[^']*'|[A-Za-z0-9_-]+`)

// lineOfKey is the line of the nth place key is written, from 0. A key in an inline table is on
// the line of the key that holds the table. It is 0 when the key isn't found.
func lineOfKey(lines []keyLine, key toml.Key, nth int) int {
	var exact []int
	holder := keyLine{}
	for _, l := range lines {
		switch {
		case hasPrefix(l.path, key): // the key, or a table under it: [servers.web.ssh] for servers.web
			exact = append(exact, l.line)
		case !l.header && hasPrefix(key, l.path) && len(l.path) > len(holder.path):
			holder = l
		}
	}
	if len(exact) > 0 {
		return exact[min(nth, len(exact)-1)]
	}
	return cmp.Or(holder.line, 0)
}
