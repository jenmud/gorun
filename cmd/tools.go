package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jenmud/gorun"
)

// parseAdd reads a gorun add argument: a catalog id, then optionally :name=value,name=value. A
// value without a name is the entry's first one, so package:nginx is package:pkg=nginx.
func parseAdd(spec string) (gorun.InitEntry, error) {
	id, rest, _ := strings.Cut(spec, ":")
	e := gorun.InitEntry{ID: id, Params: map[string]string{}}
	entry, ok := gorun.CatalogEntryByID(id)
	if !ok {
		return e, unknownEntry(id)
	}
	for i, kv := range strings.FieldsFunc(rest, func(r rune) bool { return r == ',' }) {
		k, v, ok := strings.Cut(kv, "=")
		isName := slices.ContainsFunc(entry.Params, func(p gorun.CatalogParam) bool { return p.Name == kv })
		if !ok && !isName && i == 0 && len(entry.Params) > 0 {
			k, v = entry.Params[0].Name, kv
		} else if !ok || k == "" {
			return e, fmt.Errorf("gorun add %s: %q isn't name=value", id, kv)
		}
		e.Params[k] = v
	}
	return e, nil
}

// unknownEntry says the library has no id, and what was likely meant: a near name, or a package.
func unknownEntry(id string) error {
	var ids []string
	for _, e := range gorun.Catalog() {
		ids = append(ids, e.ID)
	}
	if near := suggest(id, ids); len(near) > 0 {
		return fmt.Errorf("gorun add %s: the library has no such entry; did you mean %s?", id, near[0])
	}
	return fmt.Errorf("gorun add %s: the library has no such entry; gorun add lists them. To install the package %s: gorun add package:%s", id, id, id)
}

// askMissing asks for the values entries need and weren't given. The rest have defaults, which
// are there to change in the task it writes.
func askMissing(r *bufio.Reader, out io.Writer, entries []gorun.InitEntry) error {
	for _, e := range entries {
		entry, _ := gorun.CatalogEntryByID(e.ID)
		for _, p := range entry.Params {
			for p.Default == "" && e.Params[p.Name] == "" {
				v, err := ask(r, out, fmt.Sprintf("%s, such as %s", p.Help, p.Example), "")
				if err != nil {
					return err
				}
				e.Params[p.Name] = v
			}
		}
	}
	return nil
}

func parseAdds(specs []string) ([]gorun.InitEntry, error) {
	out := make([]gorun.InitEntry, 0, len(specs))
	for _, s := range specs {
		e, err := parseAdd(s)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// familyFor is the distribution family gorun add uses: --distro's, else the one the
// Gorunfile's server tags name (as gorun init tagged them before it wrote every distribution's
// commands), else "" for every distribution.
func familyFor(cfg *gorun.Config, distro string) (string, error) {
	if distro != "" {
		family, err := gorun.InitFamily(distro)
		if err != nil {
			return "", fmt.Errorf("--distro %s: the library has tasks for %s, or any for all of them", distro, strings.Join(gorun.Families, ", "))
		}
		return family, nil
	}
	if cfg != nil {
		if family, ok := cfg.DistroFamily(); ok {
			return family, nil
		}
	}
	return "", nil
}

// writtenFor says which distributions catalog tasks were written for.
func writtenFor(family string) string {
	if family == "" {
		return "every distribution: gorun runs each server's own part"
	}
	return gorun.FamilyLabel(family)
}

// runAdd saves catalog entries, written for distro, into the loaded Gorunfile, and shows the tasks
// it wrote. With in, a terminal, it asks for what they still need.
func runAdd(in io.Reader, w io.Writer, cfg *gorun.Config, specs []string, distro string) error {
	entries, err := parseAdds(specs)
	if err != nil {
		return err
	}
	if in != nil {
		if err := askMissing(bufio.NewReader(in), w, entries); err != nil {
			return err
		}
	}
	family, err := familyFor(cfg, distro)
	if err != nil {
		return err
	}
	names, err := cfg.AddCatalog(cfg.Path, family, entries...)
	if err != nil {
		return err
	}
	for _, e := range entries {
		entry, _ := gorun.CatalogEntryByID(e.ID)
		text, err := entry.Render(family, e.Params)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "%s\n\n", strings.TrimSpace(text))
	}
	f := fileFlag(cfg.Path)
	if found, ok := findGorunfile(); ok && sameFile(found, cfg.Path) {
		f = ""
	}
	run := strings.Join(names, " ") + f
	what := "it is an ordinary task: change it as you like, gorun won't touch it again"
	if len(names) > 1 {
		what = "they are ordinary tasks: change them as you like, gorun won't touch them again"
	}
	fmt.Fprintf(w, `added to %s, written for %s
%s

next: gorun check %s  shows what would change, and changes nothing
      gorun run %s    does it
to do it on every run, list it in a server's tasks or in a bundle
`, cfg.Path, writtenFor(family), what, run, run)
	return nil
}

// sameFile reports whether two paths are one file.
func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// shortFinding is a finding's text with only the first few of its tasks, for where it isn't the
// main thing shown.
func shortFinding(f gorun.Finding) string {
	const most = 8
	more := len(f.Tasks) - most
	if more <= 0 {
		return f.Text()
	}
	f.Tasks = f.Tasks[:most]
	return fmt.Sprintf("%s and %d more (gorun doctor --no-ssh names them all)", f.Text(), more)
}

// printFindings writes the lint findings as lines.
func printFindings(w io.Writer, findings []gorun.Finding) {
	if len(findings) == 0 {
		fmt.Fprintln(w, "no problems found")
		return
	}
	counts := map[gorun.Severity]int{}
	for _, f := range findings {
		counts[f.Severity]++
		fmt.Fprintf(w, "%-7s %s %s: %s\n", f.Severity, f.Kind, f.Name, f.Text())
		if f.Line != "" {
			fmt.Fprintf(w, "        > %s\n", f.Line)
		}
	}
	fmt.Fprintf(w, "\n%s, %s, %s\n", plural(counts[gorun.SeverityError], "error"), plural(counts[gorun.SeverityWarning], "warning"), plural(counts[gorun.SeverityInfo], "suggestion"))
}

// lintTreeNodes groups the findings by severity.
func lintTreeNodes(findings []gorun.Finding) []*treeNode {
	var nodes []*treeNode
	for _, sev := range []gorun.Severity{gorun.SeverityError, gorun.SeverityWarning, gorun.SeverityInfo} {
		group := &treeNode{label: string(sev), expanded: true}
		for _, f := range findings {
			if f.Severity == sev {
				detail := f.Message
				if f.Line != "" {
					detail += ": " + f.Line
				}
				n := &treeNode{label: f.Kind + " " + f.Name, detail: detail}
				for _, name := range f.Tasks {
					n.children = append(n.children, &treeNode{label: name})
				}
				group.children = append(group.children, n)
			}
		}
		if len(group.children) > 0 {
			group.detail = strconv.Itoa(len(group.children))
			nodes = append(nodes, group)
		}
	}
	return nodes
}

// printDoctor writes the doctor reports as lines.
func printDoctor(w io.Writer, reports []gorun.DoctorReport) {
	failed, warned := 0, 0
	for _, r := range reports {
		fmt.Fprintf(w, "%s (%s)\n", r.Server, r.Address)
		for _, c := range r.Checks {
			fmt.Fprintf(w, "  %-4s %-8s %s\n", c.Status, c.Name, c.Detail)
			if c.Fix != "" {
				fmt.Fprintf(w, "       fix: %s\n", c.Fix)
			}
		}
		switch {
		case r.Failed():
			failed++
		case r.Warned():
			warned++
		}
	}
	fmt.Fprintf(w, "\n%s: %d ready, %d with warnings, %d failing\n", plural(len(reports), "server"), len(reports)-failed-warned, warned, failed)
}

// doctorTreeNodes is a tree of servers, each with its checks and what to do about them.
func doctorTreeNodes(reports []gorun.DoctorReport) []*treeNode {
	nodes := make([]*treeNode, 0, len(reports))
	for _, r := range reports {
		n := &treeNode{label: r.Server, detail: r.Address + " — " + doctorState(r, "ready"), expanded: true}
		for _, c := range r.Checks {
			child := &treeNode{label: strings.ToUpper(string(c.Status)) + " " + c.Name, detail: c.Detail, expanded: true}
			if c.Fix != "" {
				child.children = []*treeNode{{label: "fix", detail: c.Fix, detailSep: " "}}
			}
			n.children = append(n.children, child)
		}
		nodes = append(nodes, n)
	}
	return nodes
}

// doctorProgress reports each server on stderr as its check finishes.
func doctorProgress(w io.Writer) func(gorun.DoctorReport) {
	return func(r gorun.DoctorReport) {
		fmt.Fprintf(w, "checked %s: %s\n", r.Server, doctorState(r, "ok"))
	}
}

// doctorState says how a server's checks went, with ok for a server that passed them all.
func doctorState(r gorun.DoctorReport, ok string) string {
	switch {
	case r.Failed():
		return "FAILING"
	case r.Warned():
		return "warnings"
	}
	return ok
}

// runDoctor lints the Gorunfile, checks the selected servers, and shows both as a tree or as
// lines, the Gorunfile first. It returns whether the Gorunfile has no errors and no server fails.
func runDoctor(ctx context.Context, cfg *gorun.Config, o *options, interactive bool) (bool, error) {
	if len(cfg.Servers) == 0 {
		return false, errors.New("no servers to check")
	}
	findings := problems(cfg.Lint())
	reports := cfg.Doctor(ctx, cfg.Servers, doctorProgress(os.Stderr))
	ok := !gorun.LintHasErrors(findings)
	for _, r := range reports {
		ok = ok && !r.Failed()
	}
	if interactive && !o.plain {
		file := &treeNode{label: "Gorunfile", detail: lintSummary(findings), expanded: len(findings) > 0, children: lintTreeNodes(findings)}
		return ok, runTreeTUI(cfg.Title, "doctor", append([]*treeNode{file}, doctorTreeNodes(reports)...))
	}
	fmt.Fprintln(os.Stderr)
	fmt.Fprintf(os.Stdout, "Gorunfile: %s\n", lintSummary(findings))
	for _, f := range findings {
		fmt.Fprintf(os.Stdout, "  %-7s %s %s: %s\n", f.Severity, f.Kind, f.Name, shortFinding(f))
	}
	fmt.Fprintln(os.Stdout)
	printDoctor(os.Stdout, reports)
	return ok, nil
}

// problems is the errors and warnings among findings, leaving out suggestions.
func problems(findings []gorun.Finding) []gorun.Finding {
	return slices.DeleteFunc(findings, func(f gorun.Finding) bool { return f.Severity == gorun.SeverityInfo })
}

// lintSummary says how many errors and warnings the Gorunfile has.
func lintSummary(findings []gorun.Finding) string {
	if len(findings) == 0 {
		return "no errors or warnings (gorun doctor --no-ssh lists suggestions too)"
	}
	errs := 0
	for _, f := range findings {
		if f.Severity == gorun.SeverityError {
			errs++
		}
	}
	return fmt.Sprintf("%s, %s", plural(errs, "error"), plural(len(findings)-errs, "warning"))
}

// catalogList is the whole catalog, or with -distro the entries that have tasks for it.
func catalogList(distro string) ([]gorun.CatalogEntry, error) {
	family, err := familyFor(nil, distro)
	if err != nil {
		return nil, err
	}
	return gorun.CatalogFor(family), nil
}

// familyNames lists the families an entry has tasks for, as people know them.
func familyNames(e gorun.CatalogEntry) string {
	var labels []string
	for _, f := range e.Families() {
		labels = append(labels, gorun.FamilyLabel(f))
	}
	return strings.Join(labels, "; ")
}

// printCatalog lists the catalog's entries with what each asks for.
func printCatalog(w io.Writer, entries []gorun.CatalogEntry) {
	for _, e := range entries {
		fmt.Fprintf(w, "%s — %s\n    %s\n    for: %s\n", e.ID, e.Title, e.Description, familyNames(e))
		for _, p := range e.Params {
			fmt.Fprintf(w, "    %s\n", paramLine(p, "  "))
		}
	}
	fmt.Fprintln(w, "\nadd one with: gorun add package:nginx\nit is written into your Gorunfile as an ordinary task, yours to change, for every distribution, and each server runs its own part; --distro ubuntu (or rocky, alpine, arch) writes one only")
}

// catalogTreeNodes is a tree of the catalog's entries with their params and the tasks they add.
func catalogTreeNodes(entries []gorun.CatalogEntry) []*treeNode {
	var nodes []*treeNode
	for _, e := range entries {
		n := &treeNode{label: e.ID, detail: e.Title}
		n.children = append(n.children, &treeNode{label: e.Description, detailSep: " "})
		n.children = append(n.children, &treeNode{label: "for", detail: familyNames(e), detailSep: " "})
		for _, p := range e.Params {
			n.children = append(n.children, &treeNode{label: paramLine(p, " — ")})
		}
		if names, err := e.TaskNames(e.Families()[0], e.Examples()); err == nil {
			n.children = append(n.children, &treeNode{label: "adds", detail: strings.Join(names, ", "), detailSep: " "})
		}
		n.children = append(n.children, &treeNode{label: "add it with", detail: "gorun add " + addExample(e), detailSep: " "})
		nodes = append(nodes, n)
	}
	return nodes
}

// paramLine is a param with its default, or an example of what it needs, and what it is for.
func paramLine(p gorun.CatalogParam, sep string) string {
	switch {
	case p.Default == "":
		return p.Name + sep + p.Help + ", such as " + p.Example
	case strings.HasPrefix(p.Default, "<<"), strings.Contains(p.Default, "-<<"):
		return p.Name + sep + p.Help + " (filled in for you)"
	}
	return p.Name + "=" + p.Default + sep + p.Help
}

// addExample is a gorun add argument that writes e with example values.
func addExample(e gorun.CatalogEntry) string {
	examples := e.Examples()
	var values []string
	for _, p := range e.Params {
		if v, ok := examples[p.Name]; ok {
			values = append(values, p.Name+"="+v)
		}
	}
	switch len(values) {
	case 0:
		return e.ID
	case 1:
		_, v, _ := strings.Cut(values[0], "=")
		return e.ID + ":" + v
	}
	return e.ID + ":" + strings.Join(values, ",")
}

// initFlags are what gorun init is given on the command line; the wizard asks for the rest.
type initFlags struct {
	title, servers, user, key, distro string
	adds                              []string
}

// initCheck checks the wizard's servers over SSH, calling onReport as each is done. Tests
// replace it, so they need no servers.
var initCheck = func(ctx context.Context, spec gorun.InitSpec, onReport func(gorun.DoctorReport)) ([]gorun.DoctorReport, error) {
	spec.Entries = nil
	text, err := spec.Gorunfile()
	if err != nil {
		return nil, err
	}
	var cfg gorun.Config
	if err := cfg.Load(strings.NewReader(text)); err != nil {
		return nil, err
	}
	return cfg.Doctor(ctx, cfg.Servers, onReport), nil
}

// initDryRun runs gorun check on the new Gorunfile, which changes nothing. Tests replace it.
var initDryRun = func(path string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, "check", "-f", path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// runInit writes a new Gorunfile at path. In a terminal it asks for what the flags left out,
// checks the servers can be reached, and offers a dry run of what it wrote.
func runInit(ctx context.Context, in io.Reader, out io.Writer, path string, f initFlags, interactive bool) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s exists already: gorun init never overwrites a file", path)
	}
	spec := gorun.InitSpec{Title: f.title, User: f.user, Key: f.key, Distro: f.distro}
	var err error
	if f.servers != "" {
		if spec.Servers, err = gorun.ParseInitServers(f.servers); err != nil {
			return err
		}
	}
	if spec.Entries, err = parseAdds(f.adds); err != nil {
		return err
	}
	r, ok := in.(*bufio.Reader)
	if !ok {
		r = bufio.NewReader(in)
	}
	if interactive {
		if err := initWizard(ctx, r, out, &spec, len(f.adds) > 0); err != nil {
			return err
		}
	}
	text, err := spec.Gorunfile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := file.WriteString(text); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	ff := fileFlag(path)
	if interactive {
		fmt.Fprintf(out, "\nwrote %s\n", path)
		if len(spec.Entries) > 0 {
			answer, err := ask(r, out, "Do a dry run now? It runs only the tasks' checks, to show what would change, and changes nothing [Y/n]", "y")
			if err != nil {
				return err
			}
			if strings.HasPrefix(strings.ToLower(answer), "y") {
				if err := initDryRun(path); err != nil {
					fmt.Fprintf(out, "the dry run failed: %v\n", err)
				}
			}
		}
		next := [][2]string{
			{"gorun" + ff, "pick servers and tasks, and run them"},
			{"gorun web" + ff, "the same in your browser, at http://localhost:8080"},
			{"gorun why" + ff, "after a failed run: what failed, and the likely fix"},
		}
		fmt.Fprintln(out)
		for i, n := range next {
			label := ""
			if i == 0 {
				label = "next:"
			}
			fmt.Fprintf(out, "%-6s%-*s  %s\n", label, len(next[1][0]), n[0], n[1])
		}
		return nil
	}
	fmt.Fprintf(out, "wrote %s\nnext: %-*s  checks the Gorunfile and that the servers are ready\n      %-*s  picks servers and runs\n", path, len(ff)+12, "gorun doctor"+ff, len(ff)+12, "gorun"+ff)
	return nil
}

// fileFlag is " -f PATH" for a Gorunfile that gorun wouldn't find by itself from here.
func fileFlag(path string) string {
	if filepath.Clean(path) == "Gorunfile" {
		return ""
	}
	return " -f " + path
}

// ask prints a question with its default and reads one line.
func ask(r *bufio.Reader, out io.Writer, question, def string) (string, error) {
	if def != "" {
		fmt.Fprintf(out, "%s [%s]: ", question, def)
	} else {
		fmt.Fprintf(out, "%s: ", question)
	}
	line, err := r.ReadString('\n')
	if err != nil && (err != io.EOF || line == "") {
		return "", fmt.Errorf("no answer to %q: %w", question, err)
	}
	if line = strings.TrimSpace(line); line != "" {
		return line, nil
	}
	return def, nil
}

// initWizard asks for what spec lacks: a title, servers, how to log in, and catalog tasks. It
// checks the servers can be reached before offering tasks, and when they all run one
// distribution family, offers only that family's tasks.
func initWizard(ctx context.Context, r *bufio.Reader, out io.Writer, spec *gorun.InitSpec, haveTasks bool) error {
	var err error
	if spec.Title == "" {
		if spec.Title, err = ask(r, out, "What is this Gorunfile for", "My servers"); err != nil {
			return err
		}
	}
	if err := askLogin(r, out, spec); err != nil {
		return err
	}
	if err := checkInitServers(ctx, r, out, spec); err != nil {
		return err
	}
	if haveTasks {
		return nil
	}
	return askTasks(r, out, spec)
}

// askLogin asks for the servers and how to log in to them, as far as spec lacks them.
func askLogin(r *bufio.Reader, out io.Writer, spec *gorun.InitSpec) error {
	var err error
	for len(spec.Servers) == 0 {
		answer, err := ask(r, out, "Servers: host, host:port or name=host, separated by commas", "")
		if err != nil {
			return err
		}
		if spec.Servers, err = gorun.ParseInitServers(answer); err != nil {
			fmt.Fprintln(out, "  "+err.Error())
		}
	}
	if spec.User == "" {
		if spec.User, err = ask(r, out, "SSH user (empty: as ssh does, from ~/.ssh/config or your own name)", ""); err != nil {
			return err
		}
	}
	if spec.Key == "" {
		if spec.Key, err = ask(r, out, "SSH private key (empty: as ssh does, from ~/.ssh/config, ssh-agent or your usual keys)", ""); err != nil {
			return err
		}
	}
	return nil
}

// checkInitServers logs in to each server, shows what it found, and lets the person fix what
// failed before going on. When the servers it reached all run one family, spec.Distro becomes it.
func checkInitServers(ctx context.Context, r *bufio.Reader, out io.Writer, spec *gorun.InitSpec) error {
	for {
		fmt.Fprintf(out, "\nChecking %d server(s) over SSH, changing nothing...\n", len(spec.Servers))
		reports, err := initCheck(ctx, *spec, func(rep gorun.DoctorReport) { printInitReport(out, rep) })
		if err != nil {
			return err
		}
		failed, families := 0, map[string]bool{}
		for _, rep := range reports {
			if rep.Failed() {
				failed++
			}
			families[rep.Family] = true
		}
		if failed == 0 {
			if len(families) == 1 && spec.Distro == "" {
				for family := range families {
					if family != "" {
						spec.Distro = family
						fmt.Fprintf(out, "They all run %s, so the tasks are written for it.\n", gorun.FamilyLabel(family))
					}
				}
			}
			return nil
		}
		answer, err := ask(r, out, fmt.Sprintf("%d of %d failed. [c]heck again once fixed, [e]dit the servers and login, or [g]o on anyway", failed, len(reports)), "c")
		if err != nil {
			return err
		}
		switch strings.ToLower(answer)[0] {
		case 'g':
			return nil
		case 'e':
			spec.Servers, spec.User, spec.Key = nil, "", ""
			if err := askLogin(r, out, spec); err != nil {
				return err
			}
		}
	}
}

// printInitReport is one server's line in the wizard: what it runs, or what failed and the fix.
func printInitReport(out io.Writer, rep gorun.DoctorReport) {
	system := ""
	for _, c := range rep.Checks {
		if c.Name == "system" {
			system, _, _ = strings.Cut(c.Detail, ":")
		}
	}
	if rep.Failed() {
		fmt.Fprintf(out, "  ✗ %s (%s)\n", rep.Server, rep.Address)
	} else {
		fmt.Fprintf(out, "  ✓ %s (%s) %s\n", rep.Server, rep.Address, system)
	}
	for _, c := range rep.Checks {
		if c.Status != gorun.DoctorFail {
			continue
		}
		fmt.Fprintf(out, "      %s: %s\n", c.Name, c.Detail)
		if c.Fix != "" {
			fmt.Fprintf(out, "      fix: %s\n", c.Fix)
		}
	}
}

// askTasks offers the catalog's tasks for spec's family, and asks for each pick's values.
func askTasks(r *bufio.Reader, out io.Writer, spec *gorun.InitSpec) error {
	family, err := gorun.InitFamily(spec.Distro)
	if err != nil {
		return err
	}
	catalog := gorun.CatalogFor(family)
	if family == "" {
		fmt.Fprintln(out, "\nTasks to start with. Each is written for every distribution it lists, and gorun runs each server's own part:")
	} else {
		fmt.Fprintf(out, "\nTasks to start with, for %s:\n", gorun.FamilyLabel(family))
	}
	for i, e := range catalog {
		fmt.Fprintf(out, "  %2d. %s — %s", i+1, e.ID, e.Title)
		if family == "" && len(e.Families()) < len(gorun.Families) {
			fmt.Fprintf(out, " (%s only)", familyNames(e))
		}
		fmt.Fprintln(out)
	}
	picks, err := ask(r, out, "Numbers, separated by spaces (empty: none)", "")
	if err != nil {
		return err
	}
	for _, field := range strings.Fields(picks) {
		n, err := strconv.Atoi(field)
		if err != nil || n < 1 || n > len(catalog) {
			return fmt.Errorf("%q isn't one of the numbers above", field)
		}
		e := catalog[n-1]
		entry := gorun.InitEntry{ID: e.ID, Params: map[string]string{}}
		for _, p := range e.Params {
			if strings.Contains(p.Default, "<<") {
				continue // it follows from the others
			}
			question := fmt.Sprintf("  %s: %s", e.ID, p.Help)
			if p.Default == "" {
				question += ", such as " + p.Example
			}
			for entry.Params[p.Name] == "" {
				if entry.Params[p.Name], err = ask(r, out, question, p.Default); err != nil {
					return err
				}
			}
		}
		spec.Entries = append(spec.Entries, entry)
	}
	return nil
}
