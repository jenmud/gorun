package gorun

import (
	"strings"
	"testing"
)

// Every entry renders with its defaults for each family it supports into tasks that load and
// lint without errors or warnings, and with the same task names for every family.
func TestCatalogEntriesRenderAndLoad(t *testing.T) {
	if _, err := loadCatalog(); err != nil {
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
				text, err := e.Render(family, nil)
				if err != nil {
					t.Fatal(err)
				}
				got, _ := e.TaskNames(family, nil)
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
