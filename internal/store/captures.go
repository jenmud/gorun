package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Capture is one assistant answer kept for training: the system prompt and the conversation up to
// it, its reply, and what became of it.
type Capture struct {
	ID           string
	Kind         string // "chat" or "generate"
	Conversation string // the chat it is a turn of, or "" for one asked on its own
	CreatedAt    time.Time
	User         string // who asked, when the web UI has a login
	Model        string
	Messages     string // the system prompt and the whole conversation as JSON chat messages
	Reply        string
	Tasks        string // the tasks and schedules in the reply that loaded, as TOML
	TaskNames    string
	TaskError    string // why the reply's tasks didn't load
	Repaired     bool   // the model was asked to fix its tasks
	SavedAt      time.Time
	Feedback     int    // 1 good, -1 bad, 0 not rated
	Trial        string // how the tasks' checks went on a server before saving, as JSON, or ""
}

// SaveCapture keeps an assistant answer.
func (s *Store) SaveCapture(ctx context.Context, c Capture) error {
	return s.exec(ctx, `INSERT INTO assistant_captures (id, kind, conversation, created_at, user_name, model, messages, reply, tasks, task_names, task_error, repaired, saved_at, feedback, trial)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Kind, c.Conversation, stamp(c.CreatedAt), c.User, c.Model, c.Messages, c.Reply,
		c.Tasks, c.TaskNames, c.TaskError, boolInt(c.Repaired), timeText(c.SavedAt), c.Feedback, c.Trial)
}

// MarkCaptureSaved records that the tasks of a capture were saved into a Gorunfile.
func (s *Store) MarkCaptureSaved(ctx context.Context, id string, at time.Time) error {
	return s.exec(ctx, `UPDATE assistant_captures SET saved_at = ? WHERE id = ?`, timeText(at), id)
}

// SetCaptureFeedback records the asker's rating of a capture: 1 good, -1 bad, 0 none.
func (s *Store) SetCaptureFeedback(ctx context.Context, id string, feedback int) error {
	return s.exec(ctx, `UPDATE assistant_captures SET feedback = ? WHERE id = ?`, feedback, id)
}

// Captures lists the kept answers, newest first; limit 0 lists them all.
func (s *Store) Captures(ctx context.Context, limit int) ([]Capture, error) {
	q := `SELECT id, kind, conversation, created_at, user_name, model, messages, reply, tasks, task_names, task_error, repaired, saved_at, feedback, COALESCE(trial, '')
		FROM assistant_captures ORDER BY created_at DESC, id`
	var args []any
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	return list(ctx, s, func(row scanner) (Capture, error) {
		var c Capture
		var created, saved string
		var repaired int
		if err := row.Scan(&c.ID, &c.Kind, &c.Conversation, &created, &c.User, &c.Model, &c.Messages, &c.Reply, &c.Tasks, &c.TaskNames, &c.TaskError, &repaired, &saved, &c.Feedback, &c.Trial); err != nil {
			return c, err
		}
		c.CreatedAt = readTime(created)
		c.SavedAt = readTime(saved)
		c.Repaired = repaired != 0
		return c, nil
	}, q, args...)
}

// CountCaptures counts the kept answers.
func (s *Store) CountCaptures(ctx context.Context) (int, error) {
	var n int
	err := s.queryRow(ctx, `SELECT COUNT(*) FROM assistant_captures`).Scan(&n)
	return n, err
}

// DeleteCapture removes one kept answer; an empty id removes them all.
func (s *Store) DeleteCapture(ctx context.Context, id string) error {
	if id == "" {
		return s.exec(ctx, `DELETE FROM assistant_captures`)
	}
	return s.exec(ctx, `DELETE FROM assistant_captures WHERE id = ?`, id)
}

// Outcome is how the runs of some tasks went.
type Outcome struct {
	Passed, Failed int // tasks that finished or found nothing to do, and tasks that failed
}

// TaskOutcome counts how the tasks called names did in runs that started at since or later, such
// as the tasks an assistant answer wrote, once they were saved.
func (s *Store) TaskOutcome(ctx context.Context, names []string, since time.Time) (Outcome, error) {
	var o Outcome
	if len(names) == 0 {
		return o, nil
	}
	args := []any{stamp(since)}
	for _, n := range names {
		args = append(args, n)
	}
	q := `SELECT t.state, COUNT(*) FROM tasks t JOIN runs r ON r.id = t.run_id
		WHERE r.started_at >= ? AND t.name IN (` + marks(len(names)) + `)
		GROUP BY t.state`
	rows, err := s.query(ctx, q, args...)
	if err != nil {
		return o, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var state, n int
		if err := rows.Scan(&state, &n); err != nil {
			return o, err
		}
		switch state {
		case StateDone, StateUnchanged:
			o.Passed += n
		case StateFailed:
			o.Failed += n
		}
	}
	return o, rows.Err()
}

// Setting returns a stored setting, and false when it was never set.
func (s *Store) Setting(ctx context.Context, name string) (string, bool, error) {
	var v string
	err := s.queryRow(ctx, `SELECT value FROM settings WHERE name = ?`, name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

// SetSetting stores a setting.
func (s *Store) SetSetting(ctx context.Context, name, value string) error {
	return s.exec(ctx, s.dialect.upsert("settings", []string{"name", "value"}, []string{"name"}, []string{"value"}), name, value)
}
