// Package store is the database behind gorun's history: every run, its servers and its tasks,
// in SQLite, Postgres or MySQL. The public history package wraps it for library users.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Task states, as stored. They match gorun.TaskState, which only ever adds states at the end.
const (
	StatePending = iota
	StateRunning
	StateDone
	StateFailed
	StateSkipped
	StateUnchanged
	StateWouldRun
)

// RunSummary is one run: when it started and finished, and how its tasks went.
type RunSummary struct {
	Servers    int // how many servers it ran on
	ID         string
	Title      string
	Hostname   string
	PID        int
	StartedAt  time.Time
	FinishedAt time.Time
	Finished   bool
	Success    bool
	TotalTasks int
	Failed     int
	Skipped    int
	Duration   time.Duration
	// Schedule is the schedule that started the run, or empty.
	Schedule string
	// CheckOnly is set for a check-only run (--check), which changed nothing.
	CheckOnly bool
	// LastEventAt is when the run last sent an event; zero for runs saved before it was kept.
	LastEventAt time.Time
	// MarkedStoppedAt is when someone marked the run stopped by hand (MarkRunStopped), because it
	// stopped reporting without finishing; zero otherwise. MarkedStoppedBy is who, if known.
	MarkedStoppedAt time.Time
	MarkedStoppedBy string
	// Origin is who started the run, from where, and with what; nil for runs saved before
	// gorun recorded it.
	Origin *Origin
}

// TaskDetail is one task on one server in a run.
type TaskDetail struct {
	Server   string
	Name     string
	State    int
	Command  string
	Stdout   string
	Stderr   string
	ExitCode int
	Duration time.Duration
	// StartedAt is when it started; zero if it never did, or was saved before this was kept.
	StartedAt time.Time
	EnvVars   map[string]string
	Vars      map[string]any
	// Check and Verify are the task's check and verify results, when they ran.
	Check  *Step
	Verify *Step
	// OS is the distribution the server ran, and Variant the family whose settings the task
	// ran with, when the task had distribution variants or used .OS.
	OS      string
	Variant string
}

// Include is a git include a run read: the repository, the ref asked for and the commit used.
type Include struct {
	Source string `json:"source"`
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
}

// RunDetail is a run with its servers and tasks. Tasks carry no command or output here:
// GetTask loads those for one task.
type RunDetail struct {
	RunSummary

	// Includes are the git includes the run's Gorunfile read, with the commit each one used.
	Includes []Include

	Servers []string
	Tasks   []TaskDetail

	// ServerErrors holds, by server name, why a server couldn't run its tasks at
	// all (e.g. its SSH connection failed). Such servers have no tasks recorded.
	ServerErrors map[string]string

	// The address, envvars and vars each server's plan event carried, by server name, and
	// the run's own envvars and vars.
	ServerAddress map[string]string
	ServerEnvVars map[string]map[string]string
	ServerVars    map[string]map[string]any
	RunEnvVars    map[string]string
	RunVars       map[string]any
}

// Store is an open history database.
type Store struct {
	db      *sql.DB
	dialect dialect
	keyPath string // the file with the key to the saved secrets; see secrets.go
}

// Open opens the history database at location and applies the migrations it hasn't had.
// location is an SQLite file path, or a postgres:// or mysql:// URL.
func Open(location string) (*Store, error) {
	name, dsn, err := driver(location)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(name, dsn)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, dialect: dialectOf(location), keyPath: secretKeyPath(location)}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if s.dialect == dialectSQLite {
		db.SetMaxOpenConns(1)
		_, _ = db.Exec("PRAGMA busy_timeout=5000;")
		_, _ = db.Exec("PRAGMA journal_mode=WAL;")
	} else if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect to %s: %w", Redact(location), err)
	}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// exec runs a statement that returns no rows.
func (s *Store) exec(ctx context.Context, query string, args ...any) error {
	_, err := s.db.ExecContext(ctx, s.dialect.rebind(query), s.dialect.clean(args)...)
	return err
}

// query runs a statement that returns rows.
func (s *Store) query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return s.db.QueryContext(ctx, s.dialect.rebind(query), args...)
}

// queryRow runs a statement that returns at most one row.
func (s *Store) queryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return s.db.QueryRowContext(ctx, s.dialect.rebind(query), args...)
}

// scanner is a row to read: a *sql.Row, or the current one of a *sql.Rows.
type scanner interface{ Scan(...any) error }

// list runs a statement and returns every row it gives, each read by scan.
func list[T any](ctx context.Context, s *Store, scan func(scanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := s.query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// stamp is t for a TEXT column.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// timeText is stamp, but "" for the zero time.
func timeText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return stamp(t)
}

// readTime reads a column stamp or timeText wrote, as the zero time when it is empty or bad.
func readTime(col string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, col)
	return t
}

// marks is n placeholders, for a statement's list of values.
func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

// toJSON encodes v for a TEXT column.
func toJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// fromJSON decodes a TEXT column into dst, leaving dst alone when the column is empty or bad.
func fromJSON(col sql.NullString, dst any) {
	if col.String != "" {
		_ = json.Unmarshal([]byte(col.String), dst)
	}
}

// CreateRun records the start of a run.
func (s *Store) CreateRun(ctx context.Context, id, title, hostname string, pid int, startedAt time.Time) error {
	return s.exec(ctx, s.dialect.upsert("runs", []string{"id", "title", "hostname", "pid", "started_at"}, []string{"id"}, []string{"title", "hostname", "pid", "started_at"}),
		id, title, hostname, pid, stamp(startedAt))
}

// FinishRun records how a run ended.
func (s *Store) FinishRun(ctx context.Context, runID string, success bool, total, failed, skipped int, duration time.Duration, finishedAt time.Time) error {
	return s.exec(ctx, `UPDATE runs SET finished_at=?, success=?, total_tasks=?, failed=?, skipped=?, duration_ns=?, marked_stopped_at=NULL, marked_stopped_by=NULL WHERE id=?`,
		stamp(finishedAt), boolInt(success), total, failed, skipped, int64(duration), runID)
}

// SetRunEnvVars stores a run's global envvars and vars.
func (s *Store) SetRunEnvVars(ctx context.Context, runID string, envvars map[string]string, vars map[string]any) error {
	return s.exec(ctx, `UPDATE runs SET envvars=?, vars=? WHERE id=?`, toJSON(envvars), toJSON(vars), runID)
}

// SetRunSchedule records the schedule that started a run.
func (s *Store) SetRunSchedule(ctx context.Context, runID, schedule string) error {
	return s.exec(ctx, `UPDATE runs SET schedule=? WHERE id=?`, schedule, runID)
}

// SetRunCheckOnly marks a run as check-only: only checks ran, and nothing changed.
func (s *Store) SetRunCheckOnly(ctx context.Context, runID string) error {
	return s.exec(ctx, `UPDATE runs SET check_only='1' WHERE id=?`, runID)
}

// SetRunIncludes stores the git includes a run read, with their commits.
func (s *Store) SetRunIncludes(ctx context.Context, runID string, includes []Include) error {
	return s.exec(ctx, `UPDATE runs SET includes=? WHERE id=?`, toJSON(includes), runID)
}

// AddServer records a server of a run, replacing what was saved for it.
func (s *Store) AddServer(ctx context.Context, runID, name, address string) error {
	return s.exec(ctx, s.dialect.upsert("servers", []string{"run_id", "name", "address"}, []string{"run_id", "name"}, []string{"address"}), runID, name, address)
}

// SetServerEnvVars stores a server's merged envvars and vars.
func (s *Store) SetServerEnvVars(ctx context.Context, runID, name string, envvars map[string]string, vars map[string]any) error {
	return s.exec(ctx, `UPDATE servers SET envvars=?, vars=? WHERE run_id=? AND name=?`, toJSON(envvars), toJSON(vars), runID, name)
}

// SetServerError records why a server couldn't run its tasks at all.
func (s *Store) SetServerError(ctx context.Context, runID, name, message string) error {
	return s.exec(ctx, s.dialect.upsert("servers", []string{"run_id", "name", "address", "error"}, []string{"run_id", "name"}, []string{"error"}), runID, name, "", message)
}

// PlanTask records a task as pending, unless it already has a row, so a run shows the tasks a
// server was meant to run even when it never got to them.
func (s *Store) PlanTask(ctx context.Context, runID, server, name string) error {
	return s.exec(ctx, s.dialect.upsert("tasks", taskColumns, []string{"run_id", "server", "name"}, nil),
		runID, server, name, StatePending, "", "", "", 0, 0)
}

// UpsertTask saves a task's latest state and output.
func (s *Store) UpsertTask(ctx context.Context, runID, server, name string, state int, command, stdout, stderr string, exitCode int, duration time.Duration) error {
	return s.exec(ctx, s.dialect.upsert("tasks", taskColumns, []string{"run_id", "server", "name"}, taskColumns[3:]),
		runID, server, name, state, command, stdout, stderr, exitCode, int64(duration))
}

// taskColumns are the columns PlanTask and UpsertTask write, the key first.
var taskColumns = []string{"run_id", "server", "name", "state", "command", "stdout", "stderr", "exit_code", "duration_ns"}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SetTaskStarted stores when a task started.
func (s *Store) SetTaskStarted(ctx context.Context, runID, server, name string, at time.Time) error {
	return s.exec(ctx, `UPDATE tasks SET started_at=? WHERE run_id=? AND server=? AND name=?`, stamp(at), runID, server, name)
}

// SetTaskSteps stores a task's check and verify results.
func (s *Store) SetTaskSteps(ctx context.Context, runID, server, name string, check, verify *Step) error {
	return s.setSteps(ctx, runID, server, name, steps{Check: check, Verify: verify})
}

// SetTaskOS stores a task's check and verify results with the distribution its server runs and
// the variant it ran.
func (s *Store) SetTaskOS(ctx context.Context, runID, server, name string, check, verify *Step, os, variant string) error {
	return s.setSteps(ctx, runID, server, name, steps{Check: check, Verify: verify, OS: os, Variant: variant})
}

func (s *Store) setSteps(ctx context.Context, runID, server, name string, st steps) error {
	return s.exec(ctx, `UPDATE tasks SET steps=? WHERE run_id=? AND server=? AND name=?`, toJSON(st), runID, server, name)
}

// steps is how a task's check and verify results, and its distribution, are kept in its steps
// column: a JSON column, so they need no migration.
type steps struct {
	Check   *Step  `json:"check,omitempty"`
	Verify  *Step  `json:"verify,omitempty"`
	OS      string `json:"os,omitempty"`
	Variant string `json:"variant,omitempty"`
}

// SetTaskEnvVars stores a task's merged envvars and vars.
func (s *Store) SetTaskEnvVars(ctx context.Context, runID, server, name string, envvars map[string]string, vars map[string]any) error {
	return s.exec(ctx, `UPDATE tasks SET envvars=?, vars=? WHERE run_id=? AND server=? AND name=?`,
		toJSON(envvars), toJSON(vars), runID, server, name)
}

// SetRunOrigin stores who started a run, from where, and with what.
func (s *Store) SetRunOrigin(ctx context.Context, id string, o *Origin) error {
	return s.exec(ctx, `UPDATE runs SET origin=? WHERE id=?`, toJSON(o), id)
}

// QuietAfter is how long a run may go without an event before it counts as stopped: its program
// ended without finishing it, as when it is killed or its container restarts.
const QuietAfter = time.Hour

// Quiet reports whether the run isn't finished but hasn't sent an event for QuietAfter, so its
// program has most likely stopped. A task that runs longer than that without an event looks the
// same, which is why it is only shown as stopped reporting, never changed.
func (r RunSummary) Quiet(now time.Time) bool {
	last := r.LastEventAt
	if last.IsZero() {
		last = r.StartedAt
	}
	return !r.Finished && now.Sub(last) > QuietAfter
}

// runColumns are the columns scanRun reads, in order.
const runColumns = `id,title,hostname,pid,started_at,finished_at,success,total_tasks,failed,skipped,duration_ns,schedule,check_only,origin,last_event_at,marked_stopped_at,marked_stopped_by`

// scanRun reads runColumns, followed by any extra columns, into r.
func scanRun(scan func(...any) error, r *RunSummary, extra ...any) error {
	var started, finished, schedule, checkOnly, origin, lastEvent, markedAt, markedBy sql.NullString
	var pid, success, total, failed, skipped, duration sql.NullInt64
	dest := append([]any{&r.ID, &r.Title, &r.Hostname, &pid, &started, &finished, &success, &total, &failed, &skipped, &duration, &schedule, &checkOnly, &origin, &lastEvent, &markedAt, &markedBy}, extra...)
	if err := scan(dest...); err != nil {
		return err
	}
	r.PID = int(pid.Int64)
	r.StartedAt = readTime(started.String)
	if finished.Valid {
		r.FinishedAt = readTime(finished.String)
		r.Finished = true
	}
	r.Success = success.Int64 == 1
	r.TotalTasks = int(total.Int64)
	r.Failed = int(failed.Int64)
	r.Skipped = int(skipped.Int64)
	r.Duration = time.Duration(duration.Int64)
	r.LastEventAt = readTime(lastEvent.String)
	r.MarkedStoppedAt = readTime(markedAt.String)
	r.MarkedStoppedBy = markedBy.String
	r.Schedule = schedule.String
	r.CheckOnly = checkOnly.String == "1"
	if origin.String != "" {
		r.Origin = &Origin{}
		fromJSON(origin, r.Origin)
	}
	return nil
}

// ListRuns returns every run, oldest first.
func (s *Store) ListRuns(ctx context.Context) ([]RunSummary, error) {
	return list(ctx, s, func(row scanner) (RunSummary, error) {
		var r RunSummary
		if err := scanRun(row.Scan, &r, &r.Servers); err != nil {
			return r, err
		}
		return r, nil
	}, `SELECT `+runColumns+`,(SELECT COUNT(*) FROM servers WHERE run_id=runs.id) FROM runs ORDER BY started_at ASC`)
}

// GetRun returns one run with its servers and tasks, or sql.ErrNoRows.
func (s *Store) GetRun(ctx context.Context, id string) (*RunDetail, error) {
	r := RunDetail{
		ServerErrors:  map[string]string{},
		ServerAddress: map[string]string{},
		ServerEnvVars: map[string]map[string]string{},
		ServerVars:    map[string]map[string]any{},
	}
	var env, vars, includes sql.NullString
	row := s.queryRow(ctx, `SELECT `+runColumns+`,envvars,vars,includes FROM runs WHERE id=?`, id)
	if err := scanRun(row.Scan, &r.RunSummary, &env, &vars, &includes); err != nil {
		return nil, err
	}
	fromJSON(env, &r.RunEnvVars)
	fromJSON(vars, &r.RunVars)
	fromJSON(includes, &r.Includes)

	var err error
	r.Servers, err = list(ctx, s, func(row scanner) (string, error) {
		var name, address string
		var serverErr, env, vars sql.NullString
		if err := row.Scan(&name, &address, &serverErr, &env, &vars); err != nil {
			return "", err
		}
		r.ServerAddress[name] = address
		if serverErr.String != "" {
			r.ServerErrors[name] = serverErr.String
		}
		var serverEnv map[string]string
		var serverVars map[string]any
		if fromJSON(env, &serverEnv); serverEnv != nil {
			r.ServerEnvVars[name] = serverEnv
		}
		if fromJSON(vars, &serverVars); serverVars != nil {
			r.ServerVars[name] = serverVars
		}
		return name, nil
	}, `SELECT name,address,error,envvars,vars FROM servers WHERE run_id=? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}

	// each task's check and verify come with the list, so a view can show them straight away;
	// the command's own output waits for GetTask
	r.Tasks, err = list(ctx, s, func(row scanner) (TaskDetail, error) {
		var t TaskDetail
		var duration sql.NullInt64
		var stepsCol, started sql.NullString
		if err := row.Scan(&t.Server, &t.Name, &t.State, &t.ExitCode, &duration, &stepsCol, &started); err != nil {
			return t, err
		}
		t.Duration, t.StartedAt = time.Duration(duration.Int64), readTime(started.String)
		t.readSteps(stepsCol)
		return t, nil
	}, `SELECT server,name,state,exit_code,duration_ns,steps,started_at FROM tasks WHERE run_id=? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// readSteps fills in what the task's steps column holds.
func (t *TaskDetail) readSteps(col sql.NullString) {
	var st steps
	fromJSON(col, &st)
	t.Check, t.Verify, t.OS, t.Variant = st.Check, st.Verify, st.OS, st.Variant
}

// GetTask returns one task with its command, output, envvars and vars, or sql.ErrNoRows.
func (s *Store) GetTask(ctx context.Context, runID, server, name string) (TaskDetail, error) {
	var t TaskDetail
	var duration sql.NullInt64
	var env, vars, stepsCol, started sql.NullString
	err := s.queryRow(ctx,
		`SELECT server,name,state,command,stdout,stderr,exit_code,duration_ns,envvars,vars,steps,started_at FROM tasks WHERE run_id=? AND server=? AND name=?`,
		runID, server, name).Scan(&t.Server, &t.Name, &t.State, &t.Command, &t.Stdout, &t.Stderr, &t.ExitCode, &duration, &env, &vars, &stepsCol, &started)
	if err != nil {
		return TaskDetail{}, err
	}
	t.Duration, t.StartedAt = time.Duration(duration.Int64), readTime(started.String)
	fromJSON(env, &t.EnvVars)
	fromJSON(vars, &t.Vars)
	t.readSteps(stepsCol)
	return t, nil
}

// DeleteRun removes a run with its servers and tasks.
func (s *Store) DeleteRun(ctx context.Context, id string) error {
	_ = s.exec(ctx, `DELETE FROM tasks WHERE run_id=?`, id)
	_ = s.exec(ctx, `DELETE FROM servers WHERE run_id=?`, id)
	return s.exec(ctx, `DELETE FROM runs WHERE id=?`, id)
}

// MarkRunStopped records that a run which never finished has stopped: its program ended without
// saying so, as when it is killed or its container restarts. The run is saved as failed, finished
// when it last sent an event, and marked so it is told from one that finished. It returns false
// when the run is unknown or already finished. If the run does finish later, FinishRun clears the mark.
func (s *Store) MarkRunStopped(ctx context.Context, id, by string, at time.Time) (bool, error) {
	var started, lastEvent sql.NullString
	err := s.queryRow(ctx, `SELECT started_at,last_event_at FROM runs WHERE id=? AND finished_at IS NULL`, id).Scan(&started, &lastEvent)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	start := readTime(started.String)
	end := readTime(lastEvent.String)
	if end.IsZero() || end.Before(start) {
		end = start
	}
	err = s.exec(ctx, `UPDATE runs SET finished_at=?, success=0, duration_ns=?, marked_stopped_at=?, marked_stopped_by=? WHERE id=? AND finished_at IS NULL`,
		stamp(end), int64(end.Sub(start)), stamp(at), by, id)
	return err == nil, err
}

// touchRun records that run id has just sent an event.
func (s *Store) touchRun(ctx context.Context, id string) error {
	return s.exec(ctx, `UPDATE runs SET last_event_at=? WHERE id=?`, stamp(time.Now()), id)
}

// TruncateRuns deletes all but the keep most recently started runs.
func (s *Store) TruncateRuns(ctx context.Context, keep int) error {
	ids, err := list(ctx, s, func(row scanner) (string, error) {
		var id string
		err := row.Scan(&id)
		return id, err
	}, `SELECT id FROM runs ORDER BY started_at DESC`)
	if err != nil {
		return err
	}
	for _, id := range ids[min(max(keep, 0), len(ids)):] {
		if err := s.DeleteRun(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// DefaultGorunfile names the Gorunfile kept before there could be more than one.
const DefaultGorunfile = "default"

// gorunfileName is a row's name; rows saved before names existed have none.
const gorunfileName = `COALESCE(name, '` + DefaultGorunfile + `')`

// Gorunfile returns the newest saved version of the Gorunfile called name, and false when there
// is none.
func (s *Store) Gorunfile(ctx context.Context, name string) (string, bool, error) {
	var content string
	err := s.queryRow(ctx, `SELECT content FROM gorunfiles WHERE `+gorunfileName+` = ? ORDER BY id DESC LIMIT 1`, name).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return content, true, nil
}

// SaveGorunfile keeps content as the newest version of the Gorunfile called name. It reports
// false, and saves nothing, when content is the same as the newest version.
func (s *Store) SaveGorunfile(ctx context.Context, name, content string, at time.Time) (bool, error) {
	newest, ok, err := s.Gorunfile(ctx, name)
	if err != nil || (ok && newest == content) {
		return false, err
	}
	err = s.exec(ctx, `INSERT INTO gorunfiles (name, content, saved_at) VALUES (?, ?, ?)`, name, content, stamp(at))
	return err == nil, err
}

// GorunfileVersions counts the saved versions of the Gorunfile called name.
func (s *Store) GorunfileVersions(ctx context.Context, name string) (int, error) {
	var n int
	err := s.queryRow(ctx, `SELECT COUNT(*) FROM gorunfiles WHERE `+gorunfileName+` = ?`, name).Scan(&n)
	return n, err
}

// StoredGorunfile is one Gorunfile kept in the database.
type StoredGorunfile struct {
	Name     string
	Versions int
	SavedAt  time.Time // when its newest version was saved
}

// Gorunfiles lists the Gorunfiles kept in the database, the most recently saved first.
func (s *Store) Gorunfiles(ctx context.Context) ([]StoredGorunfile, error) {
	return list(ctx, s, func(row scanner) (StoredGorunfile, error) {
		var g StoredGorunfile
		var saved string
		var last int64
		if err := row.Scan(&g.Name, &g.Versions, &saved, &last); err != nil {
			return g, err
		}
		g.SavedAt = readTime(saved)
		return g, nil
	}, `SELECT `+gorunfileName+` AS n, COUNT(*), MAX(saved_at), MAX(id) AS last FROM gorunfiles GROUP BY n ORDER BY last DESC`)
}

// DeleteGorunfile removes the Gorunfile called name, with every version of it and its files.
func (s *Store) DeleteGorunfile(ctx context.Context, name string) error {
	if err := s.exec(ctx, `DELETE FROM gorunfile_files WHERE name = ?`, name); err != nil {
		return err
	}
	return s.exec(ctx, `DELETE FROM gorunfiles WHERE `+gorunfileName+` = ?`, name)
}

// TaskRow is one task of a run, without its command or output, for stats over many runs.
type TaskRow struct {
	RunID    string
	Server   string
	Name     string
	State    int
	ExitCode int
	Duration time.Duration
}

// ServerRow is one server of a run, with the error that stopped it, if any.
type ServerRow struct {
	RunID   string
	Name    string
	Address string
	Error   string
}

// statsChunk is how many run ids one query asks about, well under every database's limit.
const statsChunk = 500

// RunRows returns the tasks and servers of the given runs, for stats: one query per chunk of
// runs rather than one per run.
func (s *Store) RunRows(ctx context.Context, ids []string) ([]TaskRow, []ServerRow, error) {
	var tasks []TaskRow
	var servers []ServerRow
	for len(ids) > 0 {
		n := min(len(ids), statsChunk)
		chunk := ids[:n]
		ids = ids[n:]
		in := marks(n)
		args := make([]any, n)
		for i, id := range chunk {
			args[i] = id
		}

		chunkTasks, err := list(ctx, s, func(row scanner) (TaskRow, error) {
			var t TaskRow
			var state, exit, duration sql.NullInt64
			err := row.Scan(&t.RunID, &t.Server, &t.Name, &state, &exit, &duration)
			t.State, t.ExitCode, t.Duration = int(state.Int64), int(exit.Int64), time.Duration(duration.Int64)
			return t, err
		}, `SELECT run_id,server,name,state,exit_code,duration_ns FROM tasks WHERE run_id IN (`+in+`)`, args...)
		if err != nil {
			return nil, nil, err
		}
		chunkServers, err := list(ctx, s, func(row scanner) (ServerRow, error) {
			var sv ServerRow
			var address, serverErr sql.NullString
			err := row.Scan(&sv.RunID, &sv.Name, &address, &serverErr)
			sv.Address, sv.Error = address.String, serverErr.String
			return sv, err
		}, `SELECT run_id,name,address,error FROM servers WHERE run_id IN (`+in+`)`, args...)
		if err != nil {
			return nil, nil, err
		}
		tasks, servers = append(tasks, chunkTasks...), append(servers, chunkServers...)
	}
	return tasks, servers, nil
}
