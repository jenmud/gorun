package store

import (
	"context"
	"fmt"
	"io/fs"
	"time"
)

// GorunfileFile is a file kept with a stored Gorunfile, such as a script its tasks run or a config
// file they install, by its slash path beside the Gorunfile.
type GorunfileFile struct {
	Path    string
	Mode    fs.FileMode
	Content []byte
}

// SaveGorunfileFiles replaces the files kept with the Gorunfile called name with files.
func (s *Store) SaveGorunfileFiles(ctx context.Context, name string, files []GorunfileFile, at time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, s.dialect.rebind(`DELETE FROM gorunfile_files WHERE name = ?`), name); err != nil {
		return err
	}
	saved := at.UTC().Format(time.RFC3339Nano)
	insert := s.dialect.rebind(`INSERT INTO gorunfile_files (name, path, mode, content, saved_at) VALUES (?, ?, ?, ?, ?)`)
	for _, f := range files {
		if _, err := tx.ExecContext(ctx, insert, name, f.Path, int64(f.Mode.Perm()), f.Content, saved); err != nil {
			return fmt.Errorf("keep %s: %w", f.Path, err)
		}
	}
	return tx.Commit()
}

// GorunfileFiles returns the files kept with the Gorunfile called name, by path.
func (s *Store) GorunfileFiles(ctx context.Context, name string) ([]GorunfileFile, error) {
	rows, err := s.query(ctx, `SELECT path, mode, content FROM gorunfile_files WHERE name = ? ORDER BY path`, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []GorunfileFile
	for rows.Next() {
		var f GorunfileFile
		var mode int64
		if err := rows.Scan(&f.Path, &mode, &f.Content); err != nil {
			return nil, err
		}
		f.Mode = fs.FileMode(mode).Perm()
		out = append(out, f)
	}
	return out, rows.Err()
}

// GorunfileFilesStamp identifies the set of files kept with the Gorunfile called name, so a copy
// of them on disk can tell it is current without reading them: "" when it has none.
func (s *Store) GorunfileFilesStamp(ctx context.Context, name string) (string, error) {
	var n int
	var saved *string
	if err := s.queryRow(ctx, `SELECT COUNT(*), MAX(saved_at) FROM gorunfile_files WHERE name = ?`, name).Scan(&n, &saved); err != nil {
		return "", err
	}
	if n == 0 || saved == nil {
		return "", nil
	}
	return fmt.Sprintf("%d@%s", n, *saved), nil
}

// GorunfileVersion is one saved version of a stored Gorunfile.
type GorunfileVersion struct {
	ID      int64
	Content string
	SavedAt time.Time
}

// GorunfileHistory returns every saved version of the Gorunfile called name, the newest first.
func (s *Store) GorunfileHistory(ctx context.Context, name string) ([]GorunfileVersion, error) {
	rows, err := s.query(ctx, `SELECT id, content, saved_at FROM gorunfiles WHERE `+gorunfileName+` = ? ORDER BY id DESC`, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []GorunfileVersion
	for rows.Next() {
		var v GorunfileVersion
		var saved string
		if err := rows.Scan(&v.ID, &v.Content, &saved); err != nil {
			return nil, err
		}
		v.SavedAt, _ = time.Parse(time.RFC3339Nano, saved)
		out = append(out, v)
	}
	return out, rows.Err()
}
