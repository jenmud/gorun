package gorun

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Every entry renders with its defaults for each family it supports into tasks that load and
// lint without errors or warnings, and with the same task names for every family.
func TestCatalogEntriesRenderAndLoad(t *testing.T) {
	if _, err := loadCatalog(); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("app.conf", nil, 0o644); err != nil { // what the file entry copies
		t.Fatal(err)
	}
	entries := Catalog()
	if len(entries) < 9 {
		t.Fatalf("catalog has %d entries", len(entries))
	}
	for _, e := range entries {
		if e.Title == "" || e.Description == "" || len(e.Families()) == 0 {
			t.Errorf("%s needs a title, description and tasks: %+v", e.ID, e)
		}
		var names string
		for _, family := range e.Families() {
			t.Run(e.ID+"/"+family, func(t *testing.T) {
				text, err := e.Render(family, e.Examples())
				if err != nil {
					t.Fatal(err)
				}
				got, _ := e.TaskNames(family, e.Examples())
				if joined := strings.Join(got, ","); names == "" {
					names = joined
				} else if joined != names {
					t.Errorf("tasks %s, but %s for another family", joined, names)
				}
				doc := "[servers]\ntasks = [\"" + got[0] + "\"]\n[servers.hosts.h]\nhostname = \"h\"\n[servers.hosts.h.ssh]\nusername = \"u\"\n\n" + text
				var cfg Config
				if err := cfg.Load(strings.NewReader(doc)); err != nil {
					t.Fatalf("doesn't load: %v\n%s", err, doc)
				}
				for _, f := range cfg.Lint() {
					if f.Severity != SeverityInfo {
						t.Errorf("lint: %s", f)
					}
				}
			})
		}
	}
}

func TestCatalogCoversEveryFamily(t *testing.T) {
	for _, family := range Families {
		if n := len(CatalogFor(family)); n < 5 {
			t.Errorf("%s has %d entries", family, n)
		}
	}
	e, _ := CatalogEntryByID("firewall-port")
	if _, err := e.Render(FamilyAlpine, nil); err == nil || !strings.Contains(err.Error(), "no tasks for Alpine") {
		t.Errorf("firewall-port on Alpine: %v", err)
	}
	pkg, _ := CatalogEntryByID("package")
	for family, want := range map[string]string{
		FamilyDebian: "apt-get install -y jq", FamilyRedHat: "dnf install -y jq",
		FamilyAlpine: "apk add --no-cache jq", FamilyArch: "pacman -Sy --needed --noconfirm jq",
	} {
		if text, err := pkg.Render(family, map[string]string{"pkg": "jq"}); err != nil || !strings.Contains(text, want) {
			t.Errorf("%s: %v\n%s", family, err, text)
		}
	}
}

func TestDistroFamily(t *testing.T) {
	for id, want := range map[string]string{
		"ubuntu": FamilyDebian, "Debian": FamilyDebian, "rocky": FamilyRedHat, "almalinux": FamilyRedHat,
		"rhel": FamilyRedHat, "Red Hat": FamilyRedHat, "fedora": FamilyRedHat, "alpine": FamilyAlpine,
		"arch": FamilyArch, "manjaro": FamilyArch,
	} {
		if got, ok := DistroFamily(id); !ok || got != want {
			t.Errorf("DistroFamily(%q) = %q, %v", id, got, ok)
		}
	}
	if got, ok := DistroFamily("mydistro", "rhel", "fedora"); !ok || got != FamilyRedHat {
		t.Errorf("ID_LIKE: %q %v", got, ok)
	}
	if _, ok := DistroFamily("opensuse-leap", "suse"); ok {
		t.Error("SUSE was given a family")
	}
}

func TestCatalogRenderRejectsUnsafeAndUnknownValues(t *testing.T) {
	e, ok := CatalogEntryByID("package")
	if !ok {
		t.Fatal("no package entry")
	}
	for _, bad := range []string{"nginx; rm -rf /", "a b", `x"y`, "$(id)", "`id`", "-y"} {
		if _, err := e.Render(FamilyDebian, map[string]string{"pkg": bad}); err == nil {
			t.Errorf("pkg %q was accepted", bad)
		}
	}
	if _, err := e.Render(FamilyDebian, map[string]string{"colour": "red"}); err == nil {
		t.Error("an unknown param was accepted")
	}
}

// Written for every distribution, each entry's tasks are, on each family, what they are when
// written for that family alone; and a family the entry has no tasks for finds no command.
func TestCatalogForEveryFamilyMatchesEachFamily(t *testing.T) {
	load := func(t *testing.T, text string) map[string]Task {
		t.Helper()
		var cfg Config
		if err := cfg.Load(strings.NewReader(text)); err != nil {
			t.Fatalf("doesn't load: %v\n%s", err, text)
		}
		return cfg.Tasks
	}
	for _, e := range Catalog() {
		t.Run(e.ID, func(t *testing.T) {
			text, err := e.Render("", e.Examples())
			if err != nil {
				t.Fatal(err)
			}
			all := load(t, text)
			for _, f := range Families {
				if !e.Supports(f) {
					for name, task := range all {
						if _, err := task.ForOS(OS{ID: f, Family: f}); err == nil {
							t.Errorf("%s on %s: want no command, since %s has no tasks for it", name, f, e.ID)
						}
					}
					continue
				}
				single, err := e.Render(f, e.Examples())
				if err != nil {
					t.Fatal(err)
				}
				for name, want := range load(t, single) {
					got, err := all[name].ForOS(OS{ID: f, Family: f})
					if err != nil {
						t.Fatalf("%s on %s: %v", name, f, err)
					}
					// a task written for every family has one description, its first family's
					got.Variant, got.Description = "", want.Description
					if !reflect.DeepEqual(got, want) {
						t.Errorf("%s on %s:\n got %+v\nwant %+v", name, f, got, want)
					}
				}
			}
		})
	}
}

// The starters come first, in their order, and are few.
func TestStarters(t *testing.T) {
	var ids []string
	for _, e := range Starters() {
		ids = append(ids, e.ID)
	}
	if got := strings.Join(ids, " "); got != "package service user file folder" {
		t.Errorf("starters = %s", got)
	}
	if first := Catalog()[0].ID; first != "package" {
		t.Errorf("the catalog starts with %s", first)
	}
}

// Values left out follow the ones given, and each must be fit for where it is written.
func TestCatalogValues(t *testing.T) {
	for _, tc := range []struct{ id, values, want, err string }{
		{"package", "pkg=nginx", "[tasks.nginx]", ""},
		{"package", "pkg=python3.11", "[tasks.python3-11]", ""},
		{"package", "pkg=nginx name=a.b", "", "isn't a usable name"},
		{"package", "", "", "needs pkg"},
		{"service", "pkg=redis svc=redis-server", "[tasks.redis-server-install]", ""},
		{"user", "user=deploy", "[tasks.user-deploy]", ""},
		{"user", "user=Deploy", "", "isn't a usable user"},
		{"file", "src=conf/a.conf dst=/etc/a/a.conf", "[tasks.copy-a-conf]", ""},
		{"file", "src=a dst=/etc/a/", "", "isn't a usable dst"},
		{"file", "src=a dst=/a mode=rw", "", "isn't a usable mode"},
		{"folder", "path=srv", "", "isn't a usable path"},
		{"folder", "path=/", "", "isn't a usable path"},
		{"folder", "path=/srv/app", "[tasks.folder-app]", ""},
	} {
		values := map[string]string{}
		for _, kv := range strings.Fields(tc.values) {
			k, v, _ := strings.Cut(kv, "=")
			values[k] = v
		}
		e, _ := CatalogEntryByID(tc.id)
		text, err := e.Render(FamilyDebian, values)
		switch {
		case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
			t.Errorf("%s %s: err = %v, want %q", tc.id, tc.values, err, tc.err)
		case tc.err == "" && (err != nil || !strings.Contains(text, tc.want)):
			t.Errorf("%s %s: %v, want %s in\n%s", tc.id, tc.values, err, tc.want, text)
		}
	}
}

// What most families share is written once, and only the odd one out gets a part.
func TestCatalogWritesSharedSettingsOnce(t *testing.T) {
	e, _ := CatalogEntryByID("user")
	text, err := e.Render("", map[string]string{"user": "bob"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(text, "useradd") != 1 || !strings.Contains(text, "[tasks.user-bob.alpine]\ncmd = \"adduser -D bob ") || strings.Contains(text, "debian") {
		t.Errorf("wrote\n%s", text)
	}
}

// Tasks are saved as they were written, comments and all, unless a line in one could be taken for
// a table's header.
func TestTaskChangesKeepTheText(t *testing.T) {
	file := filepath.Join(t.TempDir(), "Gorunfile")
	if err := os.WriteFile(file, []byte("title = \"x\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mine := "# mine\n[tasks.a]\nverify = \"true\"  # sure\ncmd = \"echo a\"\n\n[tasks.a.alpine]\ncmd = 'echo \"b\"'"
	odd := "[tasks.b]\ncmd = \"\"\"\nif true; then\n[ -f /x ]\nfi\"\"\""
	changes, err := TaskChanges(mine+"\n\n"+odd+"\n", file)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveChanges(changes); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), mine) {
		t.Errorf("not kept as written:\n%s", data)
	}
	var cfg Config
	if err := cfg.LoadFile(file); err != nil || !strings.Contains(cfg.Tasks["b"].Cmd, "[ -f /x ]\nfi") {
		t.Errorf("task b: %v\n%s", err, data)
	}
	if _, err := TaskChanges("[tasks.c]\n[[tasks.c.copy]]\nsrc = \"nope\"\ndst = \"/x\"\n", file); err == nil || !strings.Contains(err.Error(), "isn't there") {
		t.Errorf("a copy of a missing file: %v", err)
	}
}
