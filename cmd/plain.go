package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jenmud/gorun"
)

// plainPrinter prints a line per finished task for -plain runs, now that the
// logs go to the log file. Failed tasks get the tail of their stderr; verbose
// prints every task's output.
type plainPrinter struct {
	mu      sync.Mutex
	w       io.Writer
	verbose bool
	// copied is the last tenth of each copy printed, by server, task and file, so a big upload
	// prints a line every 10% and not every update.
	copied map[string]int
	// checkOnly is set for a dry run, whose summary says what would run.
	checkOnly bool
	// servers and ok feed the closing summary line; ProcessFinishedEvent has no count of either.
	servers int
	ok      int
	// aborted keeps the abort line to one per run; watchStopped silences it once Run returns.
	aborted      bool
	watchStopped bool
}

// abortLine is printed once when a -plain run is interrupted; forceQuitLine on a second interrupt.
const (
	abortLine     = "abort: received interrupt, waiting for running tasks to stop (press ctrl+c again to force quit)"
	forceQuitLine = "abort: received second interrupt, force quitting without waiting"
)

// watchAbort prints abortLine as soon as ctx is cancelled, so an interrupted run does not look
// hung while its tasks stop. It then listens for a second interrupt on the channel interrupts
// returns, and on one prints forceQuitLine and calls quit. interrupts is called only after the
// first abort, so the interrupt that cancelled ctx is not counted twice. Call stop when Run
// returns: the deferred cancel at exit stays silent.
func (p *plainPrinter) watchAbort(ctx context.Context, interrupts func() (<-chan os.Signal, func()), quit func()) (stop func()) {
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		select {
		case <-ctx.Done():
		case <-done:
			return
		}
		if !p.abort() {
			return
		}
		again, unregister := interrupts()
		defer unregister()
		select {
		case <-again:
			if p.say(forceQuitLine) {
				quit()
			}
		case <-done:
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			p.mu.Lock()
			p.watchStopped = true
			p.mu.Unlock()
			close(done)
			<-finished
		})
	}
}

// abort prints abortLine, at most once and never after the watcher was stopped. It reports
// whether it printed.
func (p *plainPrinter) abort() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.aborted || p.watchStopped {
		return false
	}
	p.aborted = true
	fmt.Fprintln(p.w, abortLine)
	return true
}

// say prints line unless the watcher was stopped, and reports whether it printed.
func (p *plainPrinter) say(line string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.watchStopped {
		return false
	}
	fmt.Fprintln(p.w, line)
	return true
}

// event prints what one run event means for the plain output.
func (p *plainPrinter) event(event any) {
	p.mu.Lock()
	defer p.mu.Unlock()

	switch ev := event.(type) {
	case gorun.TaskEvent:
		p.task(ev)
	case gorun.ServerErrorEvent:
		fmt.Fprintf(p.w, "%s: FAILED: %v\n", ev.Server, ev.Err)
	case gorun.ProcessStartedEvent:
		p.servers = len(ev.Servers)
		if p.checkOnly = ev.CheckOnly; ev.CheckOnly {
			fmt.Fprintln(p.w, "check only: running checks, nothing will change")
		}
	case gorun.ProcessFinishedEvent:
		if p.checkOnly {
			fmt.Fprintf(p.w, "%d would run, %d unchanged\n", ev.WouldRun, ev.Unchanged)
			break
		}
		fmt.Fprintf(p.w, "summary: %d servers, %d tasks, %d ok, %d unchanged, %d skipped, %d failed (%s)\n",
			p.servers, ev.TotalTasks, p.ok, ev.Unchanged, ev.Skipped, ev.Failed, ev.Duration.Round(time.Millisecond))
	case gorun.CopyProgressEvent:
		p.copyProgress(ev)
	}
}

// task prints what a task's event means: nothing until it ends, unless it is being retried.
func (p *plainPrinter) task(ev gorun.TaskEvent) {
	attempt := ""
	if ev.Attempts > 1 {
		attempt = fmt.Sprintf(", attempt %d/%d", ev.Attempt, ev.Attempts)
	}
	if ev.Variant != "" {
		attempt += ", " + ev.Variant + " part" // which distribution's commands ran
	}
	switch ev.State {
	case gorun.TaskRunning:
		if ev.Attempt > 1 {
			fmt.Fprintf(p.w, "%s: %s retrying (attempt %d/%d)\n", ev.Server, ev.Task, ev.Attempt, ev.Attempts)
			if ev.Err != nil {
				fmt.Fprintf(p.w, "    previous attempt: %v\n", ev.Err)
			}
		}
	case gorun.TaskDone:
		p.ok++
		verified := ""
		if ev.Verify != nil {
			verified = "verified, "
		}
		fmt.Fprintf(p.w, "%s: %s ok (%s%s%s)\n", ev.Server, ev.Task, verified, ev.Duration.Round(time.Millisecond), attempt)
		if p.verbose {
			p.output("stdout", ev.Stdout, outputTailLines)
			p.output("stderr", ev.Stderr, outputTailLines)
		}
	case gorun.TaskFailed:
		fmt.Fprintf(p.w, "%s: %s FAILED (exit code %d, %s%s)\n", ev.Server, ev.Task, ev.ExitCode, ev.Duration.Round(time.Millisecond), attempt)
		p.reason(ev.Err)
		if p.verbose {
			p.output("stdout", ev.Stdout, outputTailLines)
		}
		if ev.Err == nil || strings.TrimSpace(ev.Stderr) != ev.Err.Error() {
			p.output("stderr", ev.Stderr, failTailLines)
		}
	case gorun.TaskUnchanged:
		fmt.Fprintf(p.w, "%s: %s unchanged (check found nothing to do, %s%s)\n", ev.Server, ev.Task, ev.Duration.Round(time.Millisecond), attempt)
		p.checkOutput(ev.Check)
	case gorun.TaskWouldRun:
		why := "no check, so it always runs"
		if ev.Check != nil {
			why = "check found something to do"
		}
		fmt.Fprintf(p.w, "%s: %s would run (%s)\n", ev.Server, ev.Task, why)
		p.checkOutput(ev.Check)
	case gorun.TaskSkipped:
		fmt.Fprintf(p.w, "%s: %s skipped\n", ev.Server, ev.Task)
		p.reason(ev.Err)
	}
}

// reason prints why a task failed or was skipped, when it is known.
func (p *plainPrinter) reason(err error) {
	if err != nil {
		fmt.Fprintf(p.w, "    reason: %v\n", err)
	}
}

// checkOutput prints what a task's check printed, for -v.
func (p *plainPrinter) checkOutput(check *gorun.StepResult) {
	if p.verbose && check != nil {
		p.output("check output", check.Stdout+check.Stderr, outputTailLines)
	}
}

// copyProgress prints a line as a copy starts, about every 10%, and when it is done. Copies
// under copyAnnounceSize print nothing: the task's own line is enough.
func (p *plainPrinter) copyProgress(ev gorun.CopyProgressEvent) {
	if ev.Total < copyAnnounceSize {
		return
	}
	if p.copied == nil {
		p.copied = map[string]int{}
	}
	key := ev.Server + "\x00" + ev.Task + "\x00" + ev.File
	if ev.Done {
		delete(p.copied, key)
		fmt.Fprintf(p.w, "%s: %s %s\n", ev.Server, ev.Task, copyFinished(ev))
		return
	}
	tenth := int(ev.Percent / 10)
	if last, ok := p.copied[key]; ok && tenth <= last {
		return
	}
	p.copied[key] = tenth
	if ev.Bytes == 0 {
		fmt.Fprintf(p.w, "%s: %s sending %s (%s)\n", ev.Server, ev.Task, copyName(ev), formatBytes(ev.Total))
		return
	}
	fmt.Fprintf(p.w, "%s: %s sending %s %d%% (%s)\n", ev.Server, ev.Task, copyName(ev), int(ev.Percent), copySizes(ev))
}

// copyAnnounceSize is how big a copy must be for -plain to print its progress.
const copyAnnounceSize = 1 << 20

// output prints the last n lines of a task's output, indented under the task.
func (p *plainPrinter) output(name, s string, n int) {
	out := tail(s, n)
	if out == "" {
		return
	}

	fmt.Fprintf(p.w, "    %s:\n", name)
	for line := range strings.SplitSeq(out, "\n") {
		fmt.Fprintf(p.w, "      %s\n", line)
	}
}
