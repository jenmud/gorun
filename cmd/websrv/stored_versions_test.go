package websrv

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jenmud/gorun/internal/store"
)

func TestDiffLinesMarksOnlyWhatChanged(t *testing.T) {
	got := diffLines("a\nb\nc\n", "a\nX\nc\nd\n")
	var b strings.Builder
	for _, l := range got {
		b.WriteString(string(l.Op) + l.Text + "|")
	}
	if want := " a|-b|+X| c|+d|"; b.String() != want {
		t.Errorf("diffLines = %q, want %q", b.String(), want)
	}
	if added, removed := diffCounts(got); added != 2 || removed != 1 {
		t.Errorf("counts = +%d -%d, want +2 -1", added, removed)
	}
}

// Switching makes an older version current by saving it as the newest, so every version is kept
// and the switch can be undone; the page shows the diff between two versions.
func TestVersionsPageDiffAndSwitch(t *testing.T) {
	a, st := newStoredApp(t)
	ctx := context.Background()
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	texts := []string{"title = \"one\"\n", "title = \"two\"\n", "title = \"three\"\n"}
	for i, text := range texts {
		if _, err := st.SaveGorunfile(ctx, store.DefaultGorunfile, text, at.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := st.GorunfileHistory(ctx, store.DefaultGorunfile)
	// the starter version is first saved by the store, then the three above, newest first
	if len(list) != 4 || list[0].Content != texts[2] {
		t.Fatalf("history = %+v", list)
	}
	oldest := list[2]
	if oldest.Content != texts[0] {
		t.Fatalf("version %d is %q, want the first of the three", oldest.ID, oldest.Content)
	}

	page := get(t, a, "/gorunfiles/versions?name=default").Body.String()
	if !strings.Contains(page, "Versions of default") || !strings.Contains(page, "Make current") {
		t.Errorf("versions page doesn't list the versions:\n%s", page)
	}

	// the oldest against the current one: the title line changes
	diff := get(t, a, "/gorunfiles/versions?name=default&from="+itoa(oldest.ID)).Body.String()
	if !strings.Contains(diff, "- title = &#34;one&#34;") || !strings.Contains(diff, "+ title = &#34;three&#34;") {
		t.Errorf("diff doesn't show the removed line:\n%s", diff)
	}

	// switch to the oldest version: it becomes the current one, and nothing is lost
	form := url.Values{"name": {"default"}, "id": {itoa(oldest.ID)}}
	rec := postForm(t, a, "/gorunfiles/versions/switch", form)
	if msg := flashOfRec(t, rec); !strings.Contains(msg, "Switched default") {
		t.Fatalf("switch = %q", msg)
	}
	if now, _, _ := st.Gorunfile(ctx, store.DefaultGorunfile); now != texts[0] {
		t.Errorf("current text = %q, want the oldest", now)
	}
	if n, _ := st.GorunfileVersions(ctx, store.DefaultGorunfile); n != 5 {
		t.Errorf("versions = %d, want 5 with the switch kept", n)
	}
	if msg := flashOfRec(t, postForm(t, a, "/gorunfiles/versions/switch", form)); !strings.Contains(msg, "already the current") {
		t.Errorf("second switch = %q", msg)
	}
}

// postForm posts form to path and returns the response.
func postForm(t *testing.T, a *app, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	return rec
}

// flashOfRec returns the flash message a redirect carries.
func flashOfRec(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	loc, _ := url.Parse(rec.Header().Get("Location"))
	if loc == nil {
		t.Fatalf("no redirect, status %d", rec.Code)
	}
	return loc.Query().Get("flash")
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// uploadFolder posts a folder the way the Config page's folder form does: one file part per file,
// with the paths of them, and the Gorunfile to load.
func uploadFolder(t *testing.T, a *app, files map[string]string, root string) string {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	var paths []string
	for name, content := range files {
		fw, _ := mw.CreateFormFile("file", "upload")
		_, _ = fw.Write([]byte(content))
		paths = append(paths, name)
	}
	// the server pairs each part with its path by position, so the list is in the parts' order
	_ = mw.WriteField("paths", mustJSON(t, paths))
	_ = mw.WriteField("root", root)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/config/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	return flashOfRec(t, rec)
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A folder checked out from a repository imports whole: the Gorunfile you pick, its tasks and
// includes, and its scripts and files. Git's files and .env files are never kept.
func TestImportFolderKeepsEverythingTheGorunfileUses(t *testing.T) {
	t.Setenv("GORUN_CACHE_DIR", t.TempDir())
	a, st := newStoredApp(t)
	ctx := context.Background()
	folder := map[string]string{
		"repo/Gorunfile":          "title = \"fleet\"\ninclude = [\"tasks/*.toml\"]\n[servers]\ntasks = []\n[servers.hosts.localhost]\ntags = [\"x\"]\n",
		"repo/tasks/one.toml":     "[tasks.conf]\nlocal = true\ncmd_file = \"scripts/install.sh\"\nverify = \"cmp -s files/app.conf installed.conf\"\n",
		"repo/scripts/install.sh": "install -m644 files/app.conf installed.conf\n",
		"repo/files/app.conf":     "port = 80\n",
		"repo/.env":               "TOKEN=secret\n",
		"repo/.git/config":        "[core]\n",
		"repo/other/Gorunfile":    "title = \"other\"\n",
	}
	msg := uploadFolder(t, a, folder, "repo/Gorunfile")
	if !strings.Contains(msg, "Imported a Gorunfile with 1 tasks into default") {
		t.Fatalf("folder import = %q", msg)
	}
	kept, _ := st.GorunfileFiles(ctx, store.DefaultGorunfile)
	var paths []string
	for _, f := range kept {
		paths = append(paths, f.Path)
	}
	// tasks/one.toml is folded into the Gorunfile, so it isn't kept on its own
	if got := strings.Join(paths, " "); got != "files/app.conf other/Gorunfile scripts/install.sh" {
		t.Errorf("kept files = %s", got)
	}
	if content, _, _ := st.Gorunfile(ctx, store.DefaultGorunfile); strings.Contains(content, "include") {
		t.Errorf("the stored Gorunfile still includes files:\n%s", content)
	}
	if n, _ := st.GorunfileVersions(ctx, store.DefaultGorunfile); n != 2 {
		t.Errorf("the replaced Gorunfile should be kept as a version: %d", n)
	}

	// without a picked Gorunfile, the one nearest the top of the folder is used
	top := map[string]string{"repo/Gorunfile": "title = \"top\"\n", "repo/sub/Gorunfile": "title = \"deep\"\n"}
	if msg := uploadFolder(t, a, top, ""); !strings.Contains(msg, "Imported") {
		t.Errorf("default root import = %q", msg)
	}
	if content, _, _ := st.Gorunfile(ctx, store.DefaultGorunfile); !strings.Contains(content, "top") {
		t.Errorf("default root should be the top Gorunfile: %s", content)
	}
}
