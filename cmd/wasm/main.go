// Command wasm builds the gorun command for a web page, as WebAssembly:
//
//	go run ./cmd/wasm -o gorun.wasm
//
// The website runs this from its own module, for the terminal in its playground, so the terminal
// is the gorun release the website uses. The page gives gorun what a computer would: Go's own
// wasm_exec.js, a file system (globalThis.fs), a terminal (gorunTTY, see patch/term.go.txt) and a
// place for the history (gorunSQLite, see internal/store/drivers_js.go). Connections and commands
// are acted out (process_js.go in the root package).
//
// Bubble Tea and two libraries under it don't build for a web page. The files in patch fill in what
// they lack: this builds with patched copies of them, through a go.mod of its own, and leaves the
// module's go.mod and the module cache alone.
package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
)

//go:embed patch/*.go.txt
var patch embed.FS

// patches are the files in patch, and the file each becomes in a module.
var patches = []struct{ source, module, file string }{
	{"bubbletea.go.txt", "charm.land/bubbletea/v2", "tty_js.go"},
	{"term.go.txt", "github.com/charmbracelet/x/term", "term_other.go"},
	{"cancelreader.go.txt", "github.com/muesli/cancelreader", "cancelreader_default.go"},
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("wasm: ")
	out := flag.String("o", "gorun.wasm", "the file to write")
	version := flag.String("version", "", "the version gorun reports")
	flag.Parse()
	if err := build(*out, *version); err != nil {
		log.Fatal(err)
	}
}

func build(out, version string) error {
	// a fixed place, not a new one each time: Go records it in the program, and the same source
	// should give the same bytes
	work := filepath.Join(os.TempDir(), "gorun-wasm-build")
	if err := os.RemoveAll(work); err != nil {
		return err
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()

	env, err := goCommand("env", "-json", "GOMOD")
	if err != nil {
		return err
	}
	var goenv struct{ GOMOD string }
	if err := json.Unmarshal(env, &goenv); err != nil {
		return err
	}
	mod := filepath.Join(work, "go.mod")
	for _, name := range []string{"go.mod", "go.sum"} {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(goenv.GOMOD), name))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(work, name), data, 0o644); err != nil {
			return err
		}
	}

	for _, p := range patches {
		info, err := goCommand("list", "-mod=mod", "-modfile="+mod, "-m", "-json", p.module)
		if err != nil {
			return err
		}
		var m struct{ Dir, Version string }
		if err := json.Unmarshal(info, &m); err != nil {
			return err
		}
		if m.Dir == "" { // not downloaded yet
			if info, err = goCommand("mod", "download", "-json", p.module+"@"+m.Version); err != nil {
				return err
			}
			if err := json.Unmarshal(info, &m); err != nil {
				return err
			}
		}
		dir := filepath.Join(work, filepath.Base(p.source))
		if err := copyFiles(m.Dir, dir); err != nil {
			return err
		}
		data, err := patch.ReadFile("patch/" + p.source)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, p.file), data, 0o644); err != nil {
			return err
		}
		if _, err := goCommand("mod", "edit", "-replace="+p.module+"="+dir, mod); err != nil {
			return err
		}
	}
	_, err = goCommand("build", "-mod=mod", "-modfile="+mod, "-trimpath", "-buildvcs=false",
		"-ldflags", "-s -w -X main.version="+version, "-o", out, "github.com/jenmud/gorun/cmd")
	return err
}

// copyFiles copies a module's folder, without its read-only modes.
func copyFiles(from, to string) error {
	return filepath.WalkDir(from, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), data, 0o644)
	})
}

// goCommand runs the go command for WebAssembly and returns what it printed.
func goCommand(args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w", args[0], err)
	}
	return out, nil
}
