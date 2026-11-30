// Package verifytest checks bytecode.Verify against the compilers: it accepts everything they produce,
// and every mutant of their output it accepts runs without a fault.
package verifytest

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/parser"
	pycompiler "github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/stdlib"
	"github.com/samyfodil/warp/internal/warpfile"
)

var nodeWrapperParams = []string{"exports", "require", "module", "process", "internalBinding", "primordials"}

func compileJS(name, src string, module bool) (*bytecode.Artifact, error) {
	if module {
		prog, err := parser.ParseModule(name, src)
		if err != nil {
			return nil, err
		}
		return compiler.CompileModule(prog)
	}
	prog, err := parser.Parse(name, src)
	if err != nil {
		return nil, err
	}
	return compiler.Compile(prog)
}

func compileNodeLib(name, src string) (*bytecode.Artifact, error) {
	prog, err := parser.ParseWrapped(name, src, nodeWrapperParams, 0)
	if err != nil {
		return nil, err
	}
	return compiler.Compile(prog)
}

func compilePy(name, src string) (*bytecode.Artifact, error) {
	return pycompiler.CompileUnit(src, name, pycompiler.ModeExec, "")
}

// corpus is the compiler output the verifier must accept, by source.
type corpus struct {
	t        *testing.T
	units    int
	opsSeen  map[bytecode.Op]bool
	rejected []string
}

func (c *corpus) check(what string, art *bytecode.Artifact, err error) {
	if err != nil {
		return // a negative test or a source the compiler refuses: nothing was produced
	}
	c.units++
	for _, f := range art.Funcs {
		for pc := f.Entry; pc < f.Entry+f.Length; pc += bytecode.InstrSize {
			op, _, _, _ := bytecode.DecodeAt(art.Code, int(pc))
			c.opsSeen[op] = true
		}
	}
	if verr := bytecode.Verify(art); verr != nil {
		c.rejected = append(c.rejected, what+": "+verr.Error())
		return
	}
	data, eerr := warpfile.EncodeCode(art)
	if eerr != nil {
		c.t.Fatalf("%s: encode: %v", what, eerr)
	}
	if _, derr := warpfile.DecodeCode(data); derr != nil {
		c.rejected = append(c.rejected, what+": decode: "+derr.Error())
	}
}

func walkFiles(t *testing.T, root string, keep func(string) bool, each func(path, src string)) {
	t.Helper()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !keep(p) {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		each(p, string(b))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func test262Root() string {
	if r := os.Getenv("TEST262_ROOT"); r != "" {
		return r
	}
	home, _ := os.UserHomeDir()
	for _, r := range []string{"/tmp/test262", filepath.Join(home, "test262-suite")} {
		if _, err := os.Stat(filepath.Join(r, "test", "language")); err == nil {
			return r
		}
	}
	return ""
}

// TestVerifyAcceptsCompilerOutput compiles the JS and Python testdata, the node lib, the embedded
// Python stdlib and test262's corpus files, and requires Verify (and a warpfile round trip) to accept
// every artifact.
func TestVerifyAcceptsCompilerOutput(t *testing.T) {
	c := &corpus{t: t, opsSeen: map[bytecode.Op]bool{}}
	repo := filepath.Join("..", "..", "..")
	isJS := func(p string) bool { return strings.HasSuffix(p, ".js") || strings.HasSuffix(p, ".mjs") }
	for _, dir := range []string{"internal/js/runtime", "js/testdata", "cmd/warp/testdata"} {
		walkFiles(t, filepath.Join(repo, dir), isJS, func(p, src string) {
			art, err := compileJS(p, src, false)
			if err != nil {
				art, err = compileJS(p, src, true)
			}
			c.check(p, art, err)
		})
	}
	walkFiles(t, filepath.Join(repo, "nodejs"), func(p string) bool {
		return isJS(p) && !strings.Contains(p, "testdata")
	}, func(p, src string) {
		art, err := compileNodeLib(p, src)
		c.check(p, art, err)
	})
	js := c.units
	walkFiles(t, filepath.Join(repo, "internal/py/runtime/testdata"), func(p string) bool {
		return strings.HasSuffix(p, ".py")
	}, func(p, src string) {
		art, err := compilePy(p, src)
		c.check(p, art, err)
	})
	var mods []string
	fs.WalkDir(stdlib.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".py") {
			mods = append(mods, p)
		}
		return nil
	})
	for _, p := range mods {
		b, err := fs.ReadFile(stdlib.FS(), p)
		if err != nil {
			t.Fatal(err)
		}
		art, cerr := compilePy(p, string(b))
		c.check("stdlib/"+p, art, cerr)
	}
	py := c.units - js
	n262 := 0
	if root := test262Root(); root != "" {
		every := 1
		if testing.Short() {
			every = 20
		}
		i := 0
		walkFiles(t, filepath.Join(root, "test"), func(p string) bool {
			if !strings.HasSuffix(p, ".js") || strings.Contains(p, "_FIXTURE") || strings.Contains(p, "/intl402/") {
				return false
			}
			i++
			return i%every == 0
		}, func(p, src string) {
			n262++
			module := strings.Contains(src, "flags: [module]") || strings.Contains(src, "- module")
			art, err := compileJS(p, src, module)
			c.check(p, art, err)
		})
	} else {
		t.Log("test262 corpus not found: set TEST262_ROOT")
	}
	t.Logf("verified %d units: %d JS (testdata, node lib), %d Python (testdata, %d stdlib modules), %d test262 files; %d distinct opcodes",
		c.units, js, py, len(mods), n262, len(c.opsSeen))
	if len(c.rejected) > 0 {
		sort.Strings(c.rejected)
		n := min(len(c.rejected), 40)
		t.Fatalf("Verify rejected %d compiler artifacts:\n%s", len(c.rejected), strings.Join(c.rejected[:n], "\n"))
	}
}
