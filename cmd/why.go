package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/internal/hints"
	"github.com/jenmud/gorun/internal/store"
)

// failure is one way a run failed, on the servers where it failed the same way.
type failure struct {
	task, command, step string // step is "command", "verify" or "" for a server that couldn't run
	code                int
	output              []string
	servers             []string
}

// whyCommand is gorun why: it explains the newest failed run of gorunfile, or of any Gorunfile when
// none is given or it doesn't load.
func whyCommand(ctx context.Context, gorunfile string) error {
	path := getHistoryDBPath()
	st, err := store.Open(path)
	if err != nil {
		return fmt.Errorf("open the history %s: %w", store.Redact(path), err)
	}
	defer func() { _ = st.Close() }()
	title := ""
	if gorunfile != "" {
		var cfg gorun.Config
		if err := cfg.LoadFile(gorunfile); err == nil {
			title = cfg.Title
		}
	}
	return runWhy(ctx, os.Stdout, st, title, gorunfile)
}

// runWhy explains the newest failed run in st, of the Gorunfile titled title when it is set:
// what failed where, the end of what it printed, a likely fix, and what it held up.
func runWhy(ctx context.Context, w io.Writer, st *store.Store, title, gorunfile string) error {
	runs, err := st.ListRuns(ctx)
	if err != nil {
		return err
	}
	var run *store.RunSummary
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if r.Finished && !r.Success && !r.CheckOnly && (title == "" || r.Title == title) {
			run = &r
			break
		}
	}
	if run == nil {
		if title != "" {
			fmt.Fprintf(w, "No failed runs of %q in the history.\n", title)
		} else {
			fmt.Fprintln(w, "No failed runs in the history.")
		}
		return nil
	}
	d, err := st.GetRun(ctx, run.ID)
	if err != nil {
		return err
	}

	fmt.Fprintf(w, "%s, %s on %s: %d of %d tasks failed", cmpTitle(d.Title), d.StartedAt.Local().Format("Mon 2 Jan 15:04"), d.Hostname, d.Failed, d.TotalTasks)
	if d.Skipped > 0 {
		fmt.Fprintf(w, ", %d skipped", d.Skipped)
	}
	fmt.Fprintln(w)

	var fails []*failure
	add := func(f failure, server string) {
		for _, g := range fails {
			if g.task == f.task && g.step == f.step && g.code == f.code && slices.Equal(g.output, f.output) {
				g.servers = append(g.servers, server)
				return
			}
		}
		f.servers = []string{server}
		fails = append(fails, &f)
	}
	for _, server := range d.Servers {
		if msg, ok := d.ServerErrors[server]; ok {
			add(failure{output: hints.Tail(msg, 6)}, server)
		}
	}
	skipped := map[string][]string{}
	for _, t := range d.Tasks {
		switch gorun.TaskState(t.State) {
		case gorun.TaskSkipped:
			skipped[t.Server] = append(skipped[t.Server], t.Name)
		case gorun.TaskFailed:
			full, err := st.GetTask(ctx, d.ID, t.Server, t.Name)
			if err != nil {
				return err
			}
			f := failure{task: t.Name, step: "command", command: full.Command, code: full.ExitCode, output: hints.Tail(full.Stderr+"\n"+full.Stdout, 6)}
			if v := full.Verify; v != nil && v.ExitCode != 0 && full.ExitCode == 0 {
				f = failure{task: t.Name, step: "verify", command: v.Command, code: v.ExitCode, output: hints.Tail(v.Stderr+"\n"+v.Stdout, 6)}
			}
			add(f, t.Server)
		}
	}

	for _, f := range fails {
		fmt.Fprintln(w)
		where := strings.Join(f.servers, ", ")
		switch f.step {
		case "":
			fmt.Fprintf(w, "%s: couldn't run any task\n", where)
		case "verify":
			fmt.Fprintf(w, "%s: %s ran, but its verify failed with exit code %d, so the change didn't take\n", where, f.task, f.code)
		default:
			fmt.Fprintf(w, "%s: %s failed with exit code %d\n", where, f.task, f.code)
		}
		if f.command != "" {
			fmt.Fprintf(w, "  %s: %s\n", f.step, oneLine(f.command))
		}
		if len(f.output) > 0 {
			fmt.Fprintln(w, "  it printed:")
			for _, ln := range f.output {
				fmt.Fprintf(w, "    %s\n", ln)
			}
		} else if f.step != "" {
			fmt.Fprintln(w, "  it printed nothing")
		}
		if hint := hints.For(f.code, strings.Join(f.output, "\n")); hint != "" {
			fmt.Fprintf(w, "  likely fix: %s\n", hint)
		}
		var held []string
		for _, s := range f.servers {
			for _, name := range skipped[s] {
				if !slices.Contains(held, name) {
					held = append(held, name)
				}
			}
		}
		if len(held) > 0 {
			fmt.Fprintf(w, "  skipped there because of it: %s\n", strings.Join(held, ", "))
		}
		if gorunfile != "" && f.task != "" {
			fmt.Fprintf(w, "  run it again: gorun run %s%s%s\n", f.task, rerunServers(f.servers), fileFlag(gorunfile))
		}
	}
	return nil
}

func cmpTitle(t string) string {
	if t == "" {
		return "The last failed run"
	}
	return fmt.Sprintf("%q", t)
}

// oneLine shortens a command to its first line, for a heading.
func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if first, _, more := strings.Cut(s, "\n"); more {
		return first + " …"
	}
	return s
}

// rerunServers is the -s options that choose servers again.
func rerunServers(servers []string) string {
	var b strings.Builder
	for _, s := range servers {
		b.WriteString(" -s " + s)
	}
	return b.String()
}
