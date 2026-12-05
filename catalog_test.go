package gorun

import (
	"strings"
	"testing"
)

// Every entry renders with its defaults into tasks that load, and lints without errors.
func TestCatalogEntriesRenderAndLoad(t *testing.T) {
	if _, err := loadCatalog(); err != nil {
		t.Fatal(err)
	}
	entries := Catalog()
	if len(entries) < 8 {
		t.Fatalf("catalog has %d entries", len(entries))
	}
	for _, e := range entries {
		t.Run(e.ID, func(t *testing.T) {
			if e.Title == "" || e.Description == "" || len(e.Distros) == 0 {
				t.Errorf("entry needs a title, description and distros: %+v", e)
			}
			text, err := e.Render(nil)
			if err != nil {
				t.Fatal(err)
			}
			doc := "[servers]\ntasks = [\"" + firstTask(t, e) + "\"]\n[servers.hosts.h]\nhostname = \"h\"\n[servers.hosts.h.ssh]\nusername = \"u\"\n\n" + text
			var cfg Config
			if err := cfg.Load(strings.NewReader(doc)); err != nil {
				t.Fatalf("doesn't load: %v\n%s", err, doc)
			}
			for _, f := range cfg.Lint() {
				if f.Severity == SeverityError || f.Severity == SeverityWarning {
					t.Errorf("lint: %s", f)
				}
			}
		})
	}
}

func firstTask(t *testing.T, e CatalogEntry) string {
	t.Helper()
	names, err := e.TaskNames(nil)
	if err != nil || len(names) == 0 {
		t.Fatalf("task names: %v %v", names, err)
	}
	return names[0]
}

func TestCatalogRenderRejectsUnsafeAndUnknownValues(t *testing.T) {
	e, ok := CatalogEntryByID("apt-package")
	if !ok {
		t.Fatal("no apt-package")
	}
	for _, bad := range []string{"nginx; rm -rf /", "a b", `x"y`, "$(id)", "`id`", "-y"} {
		if _, err := e.Render(map[string]string{"pkg": bad}); err == nil {
			t.Errorf("pkg %q was accepted", bad)
		}
	}
	if _, err := e.Render(map[string]string{"colour": "red"}); err == nil {
		t.Error("an unknown param was accepted")
	}
	text, err := e.Render(map[string]string{"pkg": "jq", "name": "jq"})
	if err != nil || !strings.Contains(text, "apt-get install -y jq") || strings.Contains(text, "<<") {
		t.Errorf("render = %q, %v", text, err)
	}
}
