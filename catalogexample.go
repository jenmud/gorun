package gorun

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// CatalogMatch returns the catalog entry a request for tasks asks for, found by its keywords,
// or false when none fits. An entry that takes the package as a value, such as "package", is a
// pattern for any package, so an entry for a named thing, such as "docker", wins over it.
func CatalogMatch(request string) (CatalogEntry, bool) {
	text := words(request)
	var best CatalogEntry
	bestScore := 0
	for _, e := range Catalog() {
		score := 0
		for _, k := range e.Keywords {
			if hasInOrder(text, words(k), 0) {
				score += 2
			}
		}
		if score > 0 && !e.generic() {
			score++
		}
		if score > bestScore {
			best, bestScore = e, score
		}
	}
	return best, bestScore > 0
}

// maxGap is how many other words may come between a keyword's words, as in "install the htop
// package" for "install package".
const maxGap = 2

// hasInOrder reports whether want's words are in text, in order, the first anywhere from start
// and each next within maxGap words of the one before.
func hasInOrder(text, want []string, start int) bool {
	if len(want) == 0 {
		return true
	}
	end := len(text)
	if start > 0 {
		end = min(end, start+maxGap+1)
	}
	for i := start; i < end; i++ {
		if text[i] == want[0] && hasInOrder(text, want[1:], i+1) {
			return true
		}
	}
	return false
}

// generic reports whether e writes tasks for whichever package it is given.
func (e CatalogEntry) generic() bool {
	return slices.ContainsFunc(e.Params, func(p CatalogParam) bool { return p.Name == "pkg" })
}

var wordPattern = regexp.MustCompile(`[a-z0-9][a-z0-9._/+-]*`)

func words(s string) []string {
	out := wordPattern.FindAllString(strings.ToLower(s), -1)
	for i, w := range out {
		out[i] = strings.TrimRight(w, "._/+-") // a sentence's full stop
	}
	return out
}

// CatalogExample is a tested catalog entry for request, written for cfg's servers, for a model
// to base its tasks on: a small model copies a worked example far more reliably than it follows
// rules. It is empty when no entry fits, when the entry has no tasks for the servers'
// distribution, or when cfg has its tasks already. cfg may be nil.
func CatalogExample(request string, cfg *Config) string {
	e, ok := CatalogMatch(request)
	if !ok {
		return ""
	}
	family := exampleFamily(request, cfg)
	if !e.Supports(family) {
		return ""
	}
	values := guessValues(e, request)
	text, err := e.Render(family, values)
	if err != nil {
		if text, err = e.Render(family, nil); err != nil {
			return ""
		}
	}
	if cfg != nil {
		tasks, _ := catalogTasks(text)
		for name := range tasks {
			if _, ok := cfg.Tasks[name]; ok {
				return ""
			}
		}
	}
	var b strings.Builder
	// the entry's description is left out: it names every family's tools, which misleads a model
	fmt.Fprintf(&b, "\ngorun's catalog has a tested entry for this request, %q.\n", e.Title)
	b.WriteString("Its tasks, written for these servers, load and work. Base your reply on them: keep their " +
		"commands, check and verify, and change only what the request asks for")
	if len(e.Params) > 0 {
		names := make([]string, len(e.Params))
		for i, p := range e.Params {
			names[i] = fmt.Sprintf("%s (%s, here %s)", p.Name, lowerFirst(p.Help), cmpValue(values[p.Name], p.Default))
		}
		b.WriteString(", such as " + strings.Join(names, "; "))
	}
	b.WriteString(".\n\n" + strings.TrimSpace(text) + "\n")
	return b.String()
}

func cmpValue(v, d string) string {
	if v != "" {
		return v
	}
	return d
}

// exampleFamily is the family to write the example for: the one cfg's servers run, "" for a
// part per family when they run several, else the one the request names, else Debian, as
// TaskFormat says.
func exampleFamily(request string, cfg *Config) string {
	switch known, _ := serverFamilies(cfg); len(known) {
	case 1:
		return known[0]
	case 0:
	default:
		return ""
	}
	for _, w := range words(request) {
		if f, ok := DistroFamily(w); ok {
			return f
		}
	}
	return FamilyDebian
}

var (
	numberPattern   = regexp.MustCompile(`\b\d+\b`)
	portPattern     = regexp.MustCompile(`(?i)\bport\s+(\d+)\b`)
	timezonePattern = regexp.MustCompile(`\b(UTC|[A-Z][A-Za-z_]+/[A-Z][A-Za-z_]+(/[A-Z][A-Za-z_]+)?)\b`)
	installPattern  = regexp.MustCompile(`(?i)\binstall(?:s|ed|ing)?\s+(?:the\s+|a\s+)?(?:package\s+)?([a-z0-9][a-z0-9.+-]*)`)
)

// notPackages are words after "install" that don't name a package.
var notPackages = map[string]bool{"a": true, "an": true, "the": true, "and": true, "it": true, "package": true,
	"packages": true, "on": true, "every": true, "all": true, "my": true, "our": true, "some": true}

// guessValues fills in what request plainly says of e's params: a port, a number for a number,
// a time zone, and the package after "install". The params that default to the package's default,
// such as a task or service named after it, follow it. Anything else keeps its default.
func guessValues(e CatalogEntry, request string) map[string]string {
	values := map[string]string{}
	numbers := slices.Compact(numberPattern.FindAllString(request, -1))
	var pkgDefault string
	for _, p := range e.Params {
		switch {
		case p.Name == "tz":
			if m := timezonePattern.FindString(request); m != "" {
				values[p.Name] = m
			}
		case p.Name == "pkg":
			if m := installPattern.FindStringSubmatch(request); m != nil && !notPackages[strings.ToLower(m[1])] {
				values[p.Name], pkgDefault = strings.ToLower(m[1]), p.Default
			}
		case p.Name == "port" && portPattern.MatchString(request):
			values[p.Name] = portPattern.FindStringSubmatch(request)[1]
		case isNumber(p.Default) && len(numbers) == 1:
			values[p.Name] = numbers[0]
		}
	}
	if pkgDefault != "" {
		for _, p := range e.Params {
			if p.Name != "pkg" && p.Default == pkgDefault {
				values[p.Name] = values["pkg"]
			}
		}
	}
	return values
}

func isNumber(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}
