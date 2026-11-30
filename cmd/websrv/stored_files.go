package websrv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing/fstest"

	"github.com/jenmud/gorun/internal/envvars"
	"github.com/jenmud/gorun/internal/store"
)

// stampFile, in a stored Gorunfile's folder, names the set of files written there.
const stampFile = ".gorun-files"

// foldersMu keeps two loads from writing the same folder at once.
var foldersMu sync.Mutex

// storedDir returns the folder holding the files kept with the stored Gorunfile called name, or
// "" when it has none. The database is the source: the folder, in gorun's cache, is written
// afresh whenever the files kept there change, so every gorun -serve on one database runs the
// same scripts.
func (a *app) storedDir(name string) (string, error) {
	if a.store == nil || !storedNamePattern.MatchString(name) {
		return "", nil
	}
	ctx := context.Background()
	stamp, err := a.store.GorunfileFilesStamp(ctx, name)
	if err != nil {
		return "", err
	}
	base, err := storedFilesBase()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, name)
	foldersMu.Lock()
	defer foldersMu.Unlock()
	if stamp == "" {
		return "", os.RemoveAll(dir)
	}
	if have, err := os.ReadFile(filepath.Join(dir, stampFile)); err == nil && string(have) == stamp {
		return dir, nil
	}
	files, err := a.store.GorunfileFiles(ctx, name)
	if err != nil {
		return "", err
	}
	if err := writeFolder(dir, files, stamp); err != nil {
		return "", fmt.Errorf("write them to %s: %w", dir, err)
	}
	return dir, nil
}

// storedFilesBase is where stored Gorunfiles' folders are kept: stored/ in gorun's cache, beside
// its git checkouts.
func storedFilesBase() (string, error) {
	if dir := envvars.Get("GORUN_CACHE_DIR"); dir != "" {
		return filepath.Join(dir, "stored"), nil
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("no cache directory: set GORUN_CACHE_DIR: %w", err)
	}
	return filepath.Join(dir, "gorun", "stored"), nil
}

// writeFolder replaces dir with files, then marks it with stamp. It is built beside dir and
// swapped in, so a task never sees half of it.
func writeFolder(dir string, files []store.GorunfileFile, stamp string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), "."+filepath.Base(dir)+"-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	for _, f := range files {
		if !fs.ValidPath(f.Path) {
			return fmt.Errorf("%s is outside the Gorunfile's folder", f.Path)
		}
		p := filepath.Join(tmp, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p, f.Content, f.Mode.Perm()|0o600); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(tmp, stampFile), []byte(stamp), 0o600); err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.Rename(tmp, dir)
}

// importedFiles are the files of an imported zip to keep with its Gorunfile: those in the root
// Gorunfile's folder and below, by their path from it, but not the Gorunfile itself, the files it
// includes (they are folded into it), git's own files or .env files, which hold secrets.
func importedFiles(files fs.FS, root string, folded map[string]bool) ([]store.GorunfileFile, error) {
	dir := path.Dir(root)
	var out []store.GorunfileFile
	err := fs.WalkDir(files, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || p == root || folded[p] {
			return err
		}
		rel := p
		if dir != "." {
			var ok bool
			if rel, ok = strings.CutPrefix(p, dir+"/"); !ok {
				return nil
			}
		}
		if secretOrGit(rel) {
			return nil
		}
		data, err := fs.ReadFile(files, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, store.GorunfileFile{Path: rel, Mode: info.Mode().Perm(), Content: data})
		return nil
	})
	return out, err
}

// secretOrGit reports a path an import never keeps: in a .git folder, or a .env file other than an
// example of one.
func secretOrGit(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if part == ".git" {
			return true
		}
	}
	base := path.Base(p)
	return base == ".env" || (strings.HasPrefix(base, ".env.") && !strings.HasSuffix(base, ".example"))
}

// formFileData reads the uploaded file called field, at most maxImport bytes.
func formFileData(r *http.Request, field string) ([]byte, error) {
	f, _, err := r.FormFile(field)
	if err != nil {
		return nil, fmt.Errorf("pick a Gorunfile or a zip, at most 10 MB")
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxImport+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImport {
		return nil, fmt.Errorf("pick a Gorunfile or a zip, at most 10 MB")
	}
	return data, nil
}

// folderImport reads a folder the browser sent, one part per file: paths is the JSON list of each
// file's path, starting with the folder's own name, which is dropped. root is the Gorunfile to
// load, by the same path, or when empty the Gorunfile nearest the top of the folder. Files that
// git or secrets live in are never read.
func folderImport(parts []*multipart.FileHeader, paths string, root string) (fs.FS, string, error) {
	var names []string
	if err := json.Unmarshal([]byte(paths), &names); err != nil {
		return nil, "", fmt.Errorf("the folder's file list is unreadable: %w", err)
	}
	if len(names) != len(parts) {
		return nil, "", errors.New("the folder's files don't match their paths")
	}
	files, total := fstest.MapFS{}, 0
	for i, part := range parts {
		_, rel, ok := strings.Cut(names[i], "/")
		if !ok || rel == "" || secretOrGit(rel) {
			continue
		}
		name := path.Clean(rel)
		if !fs.ValidPath(name) {
			return nil, "", fmt.Errorf("the folder holds %s, outside it", names[i])
		}
		f, err := part.Open()
		if err != nil {
			return nil, "", err
		}
		b, err := io.ReadAll(io.LimitReader(f, maxFolder-int64(total)+1))
		_ = f.Close()
		if err != nil {
			return nil, "", err
		}
		if total += len(b); total > maxFolder {
			return nil, "", errors.New("the folder is more than 100 MB")
		}
		files[name] = &fstest.MapFile{Data: b, Mode: 0o644}
	}
	if root != "" {
		_, rel, ok := strings.Cut(root, "/")
		if !ok || files[path.Clean(rel)] == nil {
			return nil, "", errors.New("the Gorunfile you picked isn't in the folder")
		}
		return files, path.Clean(rel), nil
	}
	found := shallowestGorunfile(files)
	if found == "" {
		return nil, "", errors.New("the folder has no file named Gorunfile")
	}
	return files, found, nil
}

// shallowestGorunfile is the Gorunfile nearest the top of files, or "" when it has none.
func shallowestGorunfile(files fs.FS) string {
	var best string
	_ = fs.WalkDir(files, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && path.Base(p) == "Gorunfile" && (best == "" || strings.Count(p, "/") < strings.Count(best, "/")) {
			best = p
		}
		return nil
	})
	return best
}
