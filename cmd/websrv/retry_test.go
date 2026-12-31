package websrv

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
)

func TestRetryDoesNotRepeatFinishedSteps(t *testing.T) {
	dir := t.TempDir()
	path, log := filepath.Join(dir, "Gorunfile"), filepath.Join(dir, "log")
	src := "[tasks.a]\ncmd = \"echo a >> " + log + "\"\nlocal = true\n"
	for _, p := range [][2]string{{"b", "a"}, {"c", "b"}, {"d", "c"}} {
		src += "[tasks." + p[0] + "]\ncmd = \"echo " + p[0] + " >> " + log + "\"\nlocal = true\ndepends_on = [\"" + p[1] + "\"]\n"
	}
	src += "[servers.hosts.here]\ntasks = [\"d\"]\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, servers, err := planRetry(&gorun.Config{}, path, ui.AgainServer{Name: "here", Tasks: []string{"c", "d"}}, []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Run(t.Context(), servers...); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(log); string(got) != "c\nd\n" {
		t.Errorf("ran %q, want c and d only", got)
	}
}

func TestRetryNeedsASignedInUser(t *testing.T) {
	if !slices.Contains(runPaths, "/run/retry") {
		t.Error("trying again starts a run, so it needs a signed-in user")
	}
}
