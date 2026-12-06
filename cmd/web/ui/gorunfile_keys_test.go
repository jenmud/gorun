package ui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jenmud/gorun"
)

// Every TOML key of the Gorunfile's types is in GorunfileKeys, so the Help page and the editor
// know it, and every key there is a real one.
func TestGorunfileKeysCoverEveryField(t *testing.T) {
	aliases := map[string]bool{"copies": true, "upload": true, "files": true, // copy
		"src_file": true, "dst_path": true, "dest": true, "perm": true}
	// parts per distribution are tables of their own
	families := map[string]bool{"debian": true, "redhat": true, "alpine": true, "arch": true}
	for _, c := range []struct {
		path string
		v    any
	}{
		{"", gorun.Config{}}, {"ssh", gorun.SSH{}}, {"tasks.*", gorun.Task{}}, {"tasks.*.copy", gorun.Copy{}},
		{"tasks.*.debian", gorun.TaskVariant{}}, {"bundles.*", gorun.Bundle{}}, {"server_groups.*", gorun.ServerGroup{}},
		{"servers.hosts.*", gorun.Server{}}, {"servers.hosts.*.ssh", gorun.SSH{}}, {"schedule", gorun.Schedule{}},
	} {
		var table *KeyTable
		for i := range GorunfileKeys {
			if GorunfileKeys[i].Path == c.path {
				table = &GorunfileKeys[i]
			}
		}
		if table == nil {
			t.Fatalf("no table %q", c.path)
		}
		have := map[string]bool{}
		for _, k := range table.Keys {
			have[k.Name] = true
		}
		typ := reflect.TypeOf(c.v)
		fields := map[string]bool{}
		for i := range typ.NumField() {
			key, _, _ := strings.Cut(typ.Field(i).Tag.Get("toml"), ",")
			if key == "" || key == "-" || aliases[key] || families[key] {
				continue
			}
			// the top level's tables have tables of their own
			if c.path == "" && (key == "ssh" || key == "tasks" || key == "bundles" || key == "server_groups" || key == "schedule") {
				continue
			}
			fields[key] = true
			// the global [ssh] reads only config_file
			if !have[key] && c.path != "ssh" {
				t.Errorf("%s key %q (%s) is missing from GorunfileKeys", c.path, key, typ.Name())
			}
		}
		for k := range have {
			if !fields[k] && !(c.path == "" && k == "include") && !(c.path == "servers.hosts.*" && k == "tasks") {
				t.Errorf("%s key %q in GorunfileKeys isn't a field of %s", c.path, k, typ.Name())
			}
		}
	}
}
