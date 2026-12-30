package gorun

import (
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
)

// envPrelude reads the export line written by envLine from stdin and evaluates it.
const envPrelude = `IFS= read -r __gorun_env && eval "$__gorun_env" && unset __gorun_env` + "\n"

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ExpandEnv expands $VAR and ${VAR} in an envvars value from gorun's own
// environment (including .env). $$ is a literal $. A run also looks in the saved
// secrets, first; see Config.Secrets.
func ExpandEnv(value string) string {
	return os.Expand(value, func(name string) string {
		if name == "$" {
			return "$"
		}
		return os.Getenv(name)
	})
}

// envStdin returns the stdin that feeds envPrelude, or nil when there are no vars.
// The values travel over stdin rather than the command line, so they stay out of
// logs, events and the process list, and survive sudo, which resets the environment.
// The prelude must run in a plain sh: the task's own shell may not be sh, or may
// trace its commands (sh -x), which would print the values.
func envStdin(vars map[string]string) (io.Reader, error) {
	if len(vars) == 0 {
		return nil, nil
	}

	line, err := EnvLine(vars)
	if err != nil {
		return nil, err
	}

	return strings.NewReader(line + "\n"), nil
}

// EnvLine renders vars as a single `export KEY='value' ...` shell line, keys
// upper-cased and sorted.
func EnvLine(vars map[string]string) (string, error) {
	var b strings.Builder
	multiline := false
	b.WriteString("export")
	for _, k := range slices.Sorted(maps.Keys(vars)) {
		name := strings.ToUpper(k)
		if !envName.MatchString(name) {
			return "", fmt.Errorf("envvar %q is not a valid variable name", k)
		}

		v := vars[k]
		if strings.Contains(v, "\r") {
			return "", fmt.Errorf("envvar %s must not contain a carriage return", name)
		}

		fmt.Fprintf(&b, " %s=", name)
		// the line can't hold a newline, so a value with some, such as a key, joins its lines with
		// a variable that is one
		for i, line := range strings.Split(v, "\n") {
			if i > 0 {
				b.WriteString(`"$__gorun_nl"`)
				multiline = true
			}
			b.WriteString(shellQuote(line))
		}
	}
	if multiline {
		// $(...) drops trailing newlines, so an x guards this one
		return `__gorun_nl=$(printf '\nx'); __gorun_nl=${__gorun_nl%x}; ` + b.String() + `; unset __gorun_nl`, nil
	}

	return b.String(), nil
}

// envNames returns the upper-cased, sorted names of vars, for logging without the values.
func envNames(vars map[string]string) []string {
	names := make([]string, 0, len(vars))
	for k := range vars {
		names = append(names, strings.ToUpper(k))
	}
	slices.Sort(names)
	return names
}
