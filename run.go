package gorun

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/crypto/ssh"
)

// ErrTasksFailed is what Run returns when it ran and at least one task failed.
var ErrTasksFailed = errors.New("one or more tasks failed")

var (
	tracer = otel.Tracer("gorun")
	meter  = otel.Meter("gorun")

	taskExecutions, _ = meter.Int64Counter("gorun.task.executions",
		metric.WithDescription("Number of task executions"), metric.WithUnit("{execution}"))
	taskDuration, _ = meter.Float64Histogram("gorun.task.duration",
		metric.WithDescription("Task execution duration"), metric.WithUnit("s"))
	taskSkipped, _ = meter.Int64Counter("gorun.task.skipped",
		metric.WithDescription("Number of tasks skipped due to a failed dependency"), metric.WithUnit("{task}"))
)

// Run runs the given servers' tasks, or every server's when none are given. Servers run at the
// same time, up to MaxParallel. It returns an error when any task failed or no server had a
// task to run (ErrNoTasks). Progress is reported as events; see Config.OnEvent.
func (c *Config) Run(ctx context.Context, server ...Server) error {
	if c.MaxParallel < 0 {
		return errors.New("max_parallel must not be negative")
	}
	if c.Force && c.CheckOnly {
		return errors.New("force and check-only can't be used together")
	}
	hostname, _ := os.Hostname()
	if c.GorunUUID == "" {
		c.GorunUUID = fmt.Sprintf("%s-%d-%d", hostname, os.Getpid(), time.Now().UnixNano())
	}
	started := time.Now()

	secrets := newRunSecrets(c.Secrets)
	servers, err := c.plan(server, secrets)
	if err != nil {
		return err
	}
	names := make([]string, len(servers))
	total := 0
	for i, s := range servers {
		names[i] = s.Name
		total += len(s.Tasks)
	}

	origin := c.origin()
	r := &run{cfg: c, spanAttrs: runSpanSummary(c, origin), secrets: secrets}
	// one span for the whole run, carrying who started it and where; the servers' spans are its
	// children and repeat the main fields, so either can be searched by user or host
	ctx, span := tracer.Start(ctx, "gorun.run", trace.WithAttributes(runAttributes(c, origin)...))
	defer span.End()
	r.emit(ProcessStartedEvent{
		Type:      "process_started",
		GorunUUID: c.GorunUUID,
		Title:     c.Title,
		Servers:   names,
		StartedAt: started,
		Hostname:  hostname,
		PID:       os.Getpid(),
		EnvVars:   c.EnvVars,
		Vars:      c.Vars,
		Includes:  c.Includes,
		Schedule:  c.Schedule,
		CheckOnly: c.CheckOnly,
		Origin:    origin,
	})
	// every server's plan is announced before any task starts
	for _, s := range servers {
		plan := PlanEvent{Type: "plan", GorunUUID: c.GorunUUID, Server: s.Name, Address: s.Address(), Tasks: []string{}, EnvVars: s.EnvVars, Vars: s.Vars}
		for _, t := range s.Tasks {
			plan.Tasks = append(plan.Tasks, t.Name)
			plan.TaskMeta = append(plan.TaskMeta, TaskMeta{Name: t.Name, Description: t.Description, Details: t.Details, Rerun: t.Rerun,
				Check: t.Check, CheckCopies: t.CheckCopies, Verify: t.Verify, Copies: t.CopySummaries()})
		}
		r.emit(plan)
	}

	limit := len(servers)
	if c.MaxParallel > 0 {
		limit = min(limit, c.MaxParallel)
	}
	slots := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for _, s := range servers {
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				r.runServer(ctx, s)
			case <-ctx.Done():
			}
		})
	}
	wg.Wait()

	failed := int(r.failed.Load())
	r.emit(ProcessFinishedEvent{
		Type:       "process_finished",
		GorunUUID:  c.GorunUUID,
		Success:    failed == 0,
		Duration:   time.Since(started),
		TotalTasks: total,
		Failed:     failed,
		Skipped:    int(r.skipped.Load()),
		Unchanged:  int(r.unchanged.Load()),
		WouldRun:   int(r.wouldRun.Load()),
		FinishedAt: time.Now(),
	})
	span.SetAttributes(attribute.Int("gorun.tasks.total", total), attribute.Int("gorun.tasks.failed", failed),
		attribute.Int("gorun.tasks.skipped", int(r.skipped.Load())), attribute.Int("gorun.tasks.unchanged", int(r.unchanged.Load())))
	if failed > 0 {
		span.SetStatus(codes.Error, "one or more tasks failed")
		return ErrTasksFailed
	}
	return nil
}

// plan returns the servers that have something to run, sorted by name, each with its tasks in
// run order and ready to execute: the task filter applied, envvars merged and log levels set.
func (c *Config) plan(servers []Server, secrets *runSecrets) ([]Server, error) {
	if len(servers) == 0 {
		servers = c.Servers
	}
	allowed := c.selectedTaskSet()

	planned := map[string]Server{} // by name: a server given twice runs once
	for _, s := range servers {
		s.run = secrets
		s, err := c.ServerPipeline(s)
		if err != nil {
			return nil, fmt.Errorf("error building servers task execution pipeline: %w", err)
		}
		if allowed != nil {
			s.Tasks = slices.DeleteFunc(s.Tasks, func(t Task) bool { return !allowed[t.Name] })
		}
		// a server left with no tasks of its kind has nothing to do, so it isn't connected to
		if len(s.Tasks) == 0 {
			delete(planned, s.Name)
			continue
		}

		// Global vars and envvars are the lowest layer of the server's own, so templates,
		// events and dumps see them alongside the server's.
		s.Vars = withDefaults(s.Vars, c.Vars)
		s.EnvVars = withDefaults(s.EnvVars, c.EnvVars)
		s.LogLevel = cmp.Or(s.LogLevel, c.LogLevel)
		for i, t := range s.Tasks {
			if t.NeedsOS() {
				// filled in once gorun has read the server's distribution; its template
				// mistakes are found now, for every variant
				if err := c.checkVariants(&s, t); err != nil {
					return nil, fmt.Errorf("server %s: %w", s.Name, err)
				}
				continue
			}
			if s.Tasks[i], err = c.prepareTask(&s, t); err != nil {
				return nil, fmt.Errorf("server %s: %w", s.Name, err)
			}
		}
		planned[s.Name] = s
	}
	if len(planned) == 0 {
		return nil, c.noTasksError(servers)
	}
	for _, s := range planned {
		_, _, _ = s.password() // so it is hidden from the first event on
	}
	if err := secrets.failure(); err != nil {
		return nil, err // rather than run with an empty password
	}

	out := make([]Server, 0, len(planned))
	for _, s := range planned {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b Server) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// prepareTask fills in the task's templates for server, and sets its log level and environment.
func (c *Config) prepareTask(s *Server, t Task) (Task, error) {
	t, err := t.ForServer(s)
	if err != nil {
		return t, err
	}
	t.LogLevel = cmp.Or(t.LogLevel, s.LogLevel)
	// A task's environment is the global envvars, then the server's (with its groups'), then
	// its own, later ones winning. Names are upper-cased and values expand $VAR from the
	// saved secrets and gorun's environment.
	env := map[string]string{}
	for _, layer := range []map[string]string{c.EnvVars, s.EnvVars, t.EnvVars} {
		for k, v := range layer {
			env[strings.ToUpper(k)] = s.run.expand(k, v)
		}
	}
	t.EnvVars = env
	return t, nil
}

// checkVariants fills in a task that waits on the server's distribution for each family it
// has settings for, and for none, so a template mistake stops the run before anything starts.
func (c *Config) checkVariants(s *Server, t Task) error {
	for _, f := range append([]string{""}, t.VariantFamilies()...) {
		v, err := t.ForOS(OS{Family: f})
		if err != nil {
			continue // no command for this family: reported if a server turns out to run it
		}
		probe := *s
		probe.OS = OS{Family: f}
		if _, err := c.prepareTask(&probe, v); err != nil {
			return err
		}
	}
	return nil
}

// withDefaults fills the keys m doesn't set from defaults, creating m if needed.
func withDefaults[V any](m, defaults map[string]V) map[string]V {
	if len(defaults) > 0 && m == nil {
		m = map[string]V{}
	}
	for k, v := range defaults {
		if _, ok := m[k]; !ok {
			m[k] = v
		}
	}
	return m
}

// run is the state shared by every server of one Run.
type run struct {
	cfg                                  *Config
	secrets                              *runSecrets          // what its $NAMEs stand for, hidden from all it reports
	spanAttrs                            []attribute.KeyValue // the run's main fields, for every server span
	failed, skipped, unchanged, wouldRun atomic.Int64         // tasks, counted for ProcessFinishedEvent
}

// runServer connects to the server and runs its tasks: one at a time by default, or up to
// max_task_parallel at once, each after the tasks it depends on.
func (r *run) runServer(ctx context.Context, server Server) {
	c := r.cfg
	ctx, span := tracer.Start(ctx, "server.run")
	defer span.End()
	span.SetAttributes(attribute.String("server.name", server.Name), attribute.String("server.address", server.Hostname))
	span.SetAttributes(r.spanAttrs...)
	logger := NewLogger(server.LogLevel, logOutput, false).With(
		slog.String("gorun_uuid", c.GorunUUID),
		slog.Group("server", slog.String("name", server.Name), slog.String("address", server.Hostname)),
	)
	// fail reports a server that can't run at all: every one of its tasks counts as failed
	fail := func(err error) {
		err = r.secrets.error(err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		logger.ErrorContext(ctx, "error with running tasks", slog.String("reason", err.Error()))
		r.failed.Add(int64(len(server.Tasks)))
		r.emit(ServerErrorEvent{Type: "server_error", GorunUUID: c.GorunUUID, Server: server.Name, Err: err})
	}

	var client *ssh.Client
	if !server.IsLocal() {
		logger.DebugContext(ctx, "connecting to server via SSH")
		var err error
		if client, err = NewSSHClient(ctx, server); err != nil {
			fail(fmt.Errorf("error creating SSH connection: %w", err))
			return
		}
		logger.DebugContext(ctx, "connected to server via SSH")
		defer func() { _ = closeSSHClient(client) }()
	}

	if err := fillInOS(ctx, &server, probeFor(client), c.prepareTask); err != nil {
		fail(err)
		return
	}
	if server.OS.Family != "" || server.OS.ID != "" {
		span.SetAttributes(attribute.String("server.os.id", server.OS.ID), attribute.String("server.os.version", server.OS.Version),
			attribute.String("server.os.family", server.OS.Family))
		logger.DebugContext(ctx, "read the server's distribution", slog.String("os", server.OS.String()), slog.String("family", server.OS.Family))
	}

	tasks, err := NewTaskExec(client, server.Tasks...)
	if err != nil {
		fail(fmt.Errorf("error loading tasks: %w", err))
		return
	}

	limit := cmp.Or(server.MaxTaskParallel, c.MaxTaskParallel, 1)
	if limit < 0 || limit > len(tasks) { // -1 means as many as possible
		limit = len(tasks)
	}
	sr := &serverRun{
		run:     r,
		server:  &server,
		logger:  logger,
		slots:   make(chan struct{}, limit),
		done:    make(map[string]chan struct{}, len(tasks)),
		results: make(map[string]error, len(tasks)),
	}
	for _, t := range tasks {
		t.target = &server
		t.force, t.checkOnly = c.Force, c.CheckOnly
		t.logger = t.logger.With(slog.String("gorun_uuid", c.GorunUUID))
		sr.done[t.task.Name] = make(chan struct{})
	}

	if limit == 1 {
		for _, t := range tasks {
			sr.runTask(ctx, t)
		}
		return
	}
	var wg sync.WaitGroup
	for _, t := range tasks {
		wg.Go(func() { sr.runTask(ctx, t) })
	}
	wg.Wait()
}

// serverRun is the state shared by the tasks of one server in a run.
type serverRun struct {
	*run
	server *Server
	logger *slog.Logger
	slots  chan struct{} // limits how many tasks run at once

	// done has a channel per task, closed when the task finishes (done, failed or skipped),
	// so the tasks that depend on it can wait. results then holds how it went.
	done    map[string]chan struct{}
	mu      sync.Mutex
	results map[string]error
}

// event is a task event for task in the given state, with what every event of it carries.
func (sr *serverRun) event(task *TaskExec, state TaskState) TaskEvent {
	c, server, name := sr.cfg, sr.server, task.task.Name
	// envvars as written in the Gorunfile, not expanded, so secrets stay out of events
	env := make(map[string]string, len(server.EnvVars))
	for _, layer := range []map[string]string{server.EnvVars, c.Tasks[name].EnvVars} {
		for k, v := range layer {
			env[strings.ToUpper(k)] = v
		}
	}
	ev := TaskEvent{Type: "task", GorunUUID: c.GorunUUID, Server: server.Name, Task: name, State: state, EnvVars: env,
		Vars: task.task.Vars, Variant: task.task.Variant}
	if server.OS.ID != "" {
		ev.OS = server.OS.String()
	}
	return ev
}

// running is the event sent as a phase of task starts: check, run or verify.
func (sr *serverRun) running(task *TaskExec, phase Phase) TaskEvent {
	ev := sr.event(task, TaskRunning)
	ev.Phase = phase
	switch phase {
	case PhaseCheck:
		ev.Command = task.task.Check
		if task.task.CheckCopies {
			ev.Command = strings.TrimSuffix("compare copies (md5); "+task.task.Check, "; ")
		}
		return ev
	case PhaseVerify:
		ev.Command = task.task.Verify
		ev.Stdout, ev.Stderr = string(task.stdout), string(task.stderr) // the command has run
	default:
		ev.Command, _ = task.task.CommandFor(sr.server)
	}
	ev.Check = task.check // the check has run: views can show how it went
	return ev
}

// finish records how the named task went and lets the tasks that depend on it go on.
func (sr *serverRun) finish(name string, err error) {
	sr.mu.Lock()
	sr.results[name] = err
	sr.mu.Unlock()
	close(sr.done[name])
}

// skip reports a task that doesn't run because of err.
func (sr *serverRun) skip(ctx context.Context, task *TaskExec, err error) {
	name := task.task.Name
	ev := sr.event(task, TaskSkipped)
	ev.Command, _ = task.task.CommandFor(sr.server)
	ev.Stderr, ev.Err = err.Error(), err
	sr.emit(ev)
	sr.skipped.Add(1)
	taskSkipped.Add(ctx, 1, metric.WithAttributes(attribute.String("task.name", name), attribute.String("server.name", sr.server.Name)))
	sr.finish(name, err)
}

// waitForTurn waits for the tasks that task depends on, then for a free slot, which the caller
// gives back. It returns an error when the task can't run: ctx's when the run is cancelled, or
// one that names the dependency that failed or was skipped.
func (sr *serverRun) waitForTurn(ctx context.Context, task Task) error {
	for _, dep := range task.DependsOn {
		if ch, ok := sr.done[dep]; ok {
			select {
			case <-ch:
			case <-ctx.Done():
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	sr.mu.Lock()
	i := slices.IndexFunc(task.DependsOn, func(dep string) bool { return sr.results[dep] != nil })
	sr.mu.Unlock()
	if i >= 0 {
		return fmt.Errorf("dependent task (%s) failed, aborting task (%s)", task.DependsOn[i], task.Name)
	}
	select {
	case sr.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// runTask runs one task once the tasks it depends on have finished, retrying it as its retries
// allow. It is skipped when one of those tasks failed or was skipped, or the run is cancelled.
func (sr *serverRun) runTask(ctx context.Context, task *TaskExec) {
	c, server, name := sr.cfg, sr.server, task.task.Name
	logger := sr.logger.With(slog.String("task", name))
	if err := sr.waitForTurn(ctx, task.task); err != nil {
		if err == ctx.Err() {
			logger.WarnContext(ctx, "task skipped due to cancellation", slog.String("reason", err.Error()))
		} else {
			logger.ErrorContext(ctx, "error with running tasks", slog.String("reason", err.Error()))
		}
		sr.skip(ctx, task, err)
		return
	}
	defer func() { <-sr.slots }()

	task.progress = func(p CopyProgress) {
		sr.emit(CopyProgressEvent{
			Type:           "copy_progress",
			GorunUUID:      c.GorunUUID,
			Server:         server.Name,
			Task:           name,
			File:           p.File,
			Bytes:          p.Bytes,
			Total:          p.Total,
			Percent:        p.Percent(),
			BytesPerSecond: p.BytesPerSecond(),
			Elapsed:        p.Elapsed,
			Done:           p.Done,
		})
	}

	// events carry attempt numbers only when the task has retries
	attempts := task.task.Attempts()
	numbered := func(ev *TaskEvent, attempt int) {
		if attempts > 1 {
			ev.Attempt, ev.Attempts = attempt, attempts
		}
	}
	started := time.Now()
	var err error
	attempt := 1
	for ; ; attempt++ {
		var previous TaskEvent
		if attempt > 1 {
			// the attempt's first event carries the last one's failure, to explain why the task
			// is running again
			previous.ExitCode, previous.Stderr, previous.Err = task.exitCode, string(task.stderr), err
			task.resetForRetry()
		}
		task.onPhase = func(phase Phase) {
			ev := sr.running(task, phase)
			numbered(&ev, attempt)
			ev.StartedAt = started
			if previous.Err != nil {
				ev.ExitCode, ev.Stderr, ev.Err = previous.ExitCode, previous.Stderr, previous.Err
				previous = TaskEvent{}
			}
			sr.emit(ev)
		}

		err = task.Execute(ctx)
		if err == nil || task.stopped || ctx.Err() != nil || attempt == attempts {
			break
		}
		retry := []any{slog.Int("attempt", attempt), slog.Int("attempts", attempts), slog.String("reason", err.Error())}
		if !task.task.CanRetry() {
			task.appendStderr("not retried: task is marked unsafe to rerun (set retry_unsafe = true to override)")
			logger.WarnContext(ctx, "task failed; not retrying because it is marked unsafe to rerun", retry...)
			break
		}
		logger.WarnContext(ctx, "task failed, retrying", append(retry, slog.Duration("delay", task.task.RetryDelayDuration()))...)
		if !task.waitForRetry(ctx) {
			break
		}
	}

	if err != nil && !task.stopped {
		for _, name := range sr.emptyNames(task.task) {
			task.appendStderr(fmt.Sprintf("gorun: $%s was empty: no secret called %s is saved, and it isn't set in gorun's environment", name, strings.ToUpper(name)))
		}
	}
	ev := sr.event(task, TaskDone)
	numbered(&ev, attempt)
	switch {
	case err != nil:
		sr.failed.Add(1)
		ev.State, ev.Err = TaskFailed, err
	case task.unchanged:
		sr.unchanged.Add(1)
		ev.State = TaskUnchanged
	case task.wouldRun:
		sr.wouldRun.Add(1)
		ev.State = TaskWouldRun
	}
	ev.Phase, ev.Check, ev.Verify = task.phase, task.check, task.verify
	if ev.Command = task.command; ev.Command == "" {
		ev.Command, _ = task.task.CommandFor(server)
	}
	ev.Stdout, ev.Stderr, ev.ExitCode = string(task.stdout), string(task.stderr), task.exitCode
	ev.StartedAt, ev.Duration = started, time.Since(started)
	sr.emit(ev)
	sr.finish(name, err)
}

// emptyNames are the $NAMEs behind the envvars task's commands use that nothing filled in: a likely
// cause when it fails, and one the command's own error rarely names.
func (sr *serverRun) emptyNames(task Task) []string {
	commands := task.Cmd + "\n" + task.Check + "\n" + task.Verify
	written := sr.event(&TaskExec{task: task}, TaskFailed).EnvVars
	var names []string
	for _, k := range slices.Sorted(maps.Keys(written)) {
		if !strings.Contains(commands, k) {
			continue
		}
		os.Expand(written[k], func(name string) string {
			if envName.MatchString(name) && !slices.Contains(names, name) {
				if _, ok := sr.secrets.value(name, k); !ok {
					names = append(names, name)
				}
			}
			return ""
		})
	}
	return names
}

// quietRuns holds the configs whose runs aren't published to NATS: trial runs no one watches,
// such as TryChecks'.
var quietRuns sync.Map

// emit hides the run's secrets in an event, and sends it to the OnEvent callback and the Recorder, if they are set, and publishes
// it to NATS when a publisher is available.
func (r *run) emit(event any) {
	c := r.cfg
	event = r.secrets.event(event)
	if c.OnEvent != nil {
		c.OnEvent(event)
	}
	if c.Recorder != nil {
		c.Recorder.Record(event)
	}
	if _, quiet := quietRuns.Load(c); publishing() && !quiet {
		if data, err := json.Marshal(event); err == nil {
			publish(data)
		}
	}
}
