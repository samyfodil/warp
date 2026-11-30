package runtime

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/parser"
	"github.com/samyfodil/warp/internal/py/stdlib"
	"github.com/samyfodil/warp/internal/unitcache"
	"github.com/samyfodil/warp/internal/warpfile"
)

// importWith runs a program importing modx from dir in a new runtime, with -B when noWrite, and
// returns what the module wrote to out.
func importWith(t *testing.T, dir, out string, noWrite bool) string {
	t.Helper()
	return importWithStore(t, dir, out, noWrite, nil)
}

// importWithStore is importWith with the unit store st.
func importWithStore(t *testing.T, dir, out string, noWrite bool, st unitcache.Store) string {
	t.Helper()
	os.Remove(out)
	prog := fmt.Sprintf("import sys\nsys.dont_write_bytecode = %s\nsys.path.insert(0, %q)\nimport modx\n", map[bool]string{false: "False", true: "True"}[noWrite], dir)
	art, err := compiler.Compile(prog, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if noWrite {
		cfg.Flags.DontWriteBytecode = 1
	}
	r, err := New(art, Options{MaxStack: 1 << 20, Host: hostos.Real(), UnitStore: st, Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestModuleCodeCache(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", cache)
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	src := filepath.Join(dir, "modx.py")
	write := func(x int) {
		body := fmt.Sprintf("X = %d\nopen(%q, 'w').write(str(X))\n", x, out)
		if err := os.WriteFile(src, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pycs := func() []string {
		m, err := filepath.Glob(filepath.Join(dir, "__pycache__", "modx.*.pyc"))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	mtime := time.Unix(1_700_000_000, 0)
	write(1)
	os.Chtimes(src, mtime, mtime)
	if got := importWith(t, dir, out, false); got != "1" || len(pycs()) != 1 {
		t.Fatalf("first import: X = %q, %d cached files", got, len(pycs()))
	}

	// Same size and mtime: the cached code is taken for the source's, as CPython takes it.
	write(2)
	os.Chtimes(src, mtime, mtime)
	if got := importWith(t, dir, out, false); got != "1" {
		t.Errorf("source unchanged in size and mtime: ran X = %s, want the cached 1", got)
	}

	// A new mtime makes it stale: compiled again and cached again.
	later := mtime.Add(time.Hour)
	os.Chtimes(src, later, later)
	if got := importWith(t, dir, out, false); got != "2" {
		t.Errorf("source with a new mtime: ran X = %s, want 2", got)
	}
	write(3)
	os.Chtimes(src, later, later)
	if got := importWith(t, dir, out, false); got != "2" {
		t.Errorf("rewritten cache: ran X = %s, want the cached 2", got)
	}

	// sys.dont_write_bytecode reads the cache and writes none.
	for _, p := range pycs() {
		os.Remove(p)
	}
	if got := importWith(t, dir, out, true); got != "3" || len(pycs()) != 0 {
		t.Errorf("dont_write_bytecode: X = %q, %d cached files", got, len(pycs()))
	}

	// A corrupt cache is a miss, and is replaced.
	if got := importWith(t, dir, out, false); got != "3" || len(pycs()) != 1 {
		t.Fatalf("X = %q, %d cached files", got, len(pycs()))
	}
	if err := os.WriteFile(pycs()[0], []byte("not a pyc at all, but long enough to have a header"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := importWith(t, dir, out, false); got != "3" {
		t.Errorf("corrupt cache: X = %q, want 3", got)
	}
	if b, err := os.ReadFile(pycs()[0]); err != nil || len(b) < 100 {
		t.Errorf("corrupt cache not replaced: %d bytes, %v", len(b), err)
	}
}

// countStore is a unit store in memory that counts what it is given.
type countStore struct {
	mu    sync.Mutex
	units map[unitcache.Key][]byte
	gets  int
	puts  int
}

func (c *countStore) Get(k unitcache.Key) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gets++
	return c.units[k]
}

func (c *countStore) Put(k unitcache.Key, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.puts++
	c.units[k] = b
}

// withoutFrozenUnits runs f with the process's memo of standard library units empty, so imports
// go to the unit store.
func withoutFrozenUnits(f func()) {
	frozenMu.Lock()
	saved := frozenUnits
	frozenUnits = map[unitKey]frozenUnit{}
	frozenMu.Unlock()
	defer func() {
		frozenMu.Lock()
		frozenUnits = saved
		frozenMu.Unlock()
	}()
	f()
}

// TestEmbeddedCodeCache: the standard library's units go to the unit store and are read back from
// it by the next runtime, which compiles none; -B writes none; a broken unit is compiled again;
// with no store nothing is written to the user's cache directory.
func TestEmbeddedCodeCache(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", cache)
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	if err := os.WriteFile(filepath.Join(dir, "modx.py"), []byte(fmt.Sprintf("import colorsys\nopen(%q, 'w').write(str(colorsys.rgb_to_hsv(1, 1, 1)))\n", out)), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(noWrite bool, st unitcache.Store) {
		t.Helper()
		withoutFrozenUnits(func() {
			if got := importWithStore(t, dir, out, noWrite, st); got != "(0.0, 0.0, 1)" {
				t.Fatalf("colorsys.rgb_to_hsv(1, 1, 1) = %q", got)
			}
		})
	}
	off := &countStore{units: map[unitcache.Key][]byte{}}
	run(true, off)
	if off.puts != 0 || off.gets == 0 {
		t.Fatalf("-B: %d puts, %d gets", off.puts, off.gets)
	}
	st := &countStore{units: map[unitcache.Key][]byte{}}
	run(false, st)
	if st.puts == 0 {
		t.Fatal("no unit stored")
	}
	found := false
	for _, b := range st.units {
		a, err := warpfile.DecodeCode(b)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(a.SourceName) == "colorsys.py" {
			found = true
			src, _ := stdlib.Source("colorsys")
			if a.Source != src {
				t.Error("colorsys unit is not of its source")
			}
		}
	}
	if !found {
		t.Error("colorsys not in the store")
	}
	puts := st.puts
	run(false, st)
	if st.puts != puts {
		t.Fatalf("second runtime compiled %d units again", st.puts-puts)
	}
	for k := range st.units {
		st.units[k] = []byte("broken")
	}
	run(false, st)
	if st.puts == puts {
		t.Error("broken units were not replaced")
	}
	run(false, nil)
	if entries, err := os.ReadDir(cache); err != nil || len(entries) != 0 {
		t.Errorf("a runtime without a store wrote to the cache directory: %v %v", entries, err)
	}
}

// Code compiled at one -O level is never taken for another's: -OO drops docstrings, -O asserts.
func TestCodeCacheOptimizeLevel(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", cache)
	out := filepath.Join(t.TempDir(), "out")
	st := &countStore{units: map[unitcache.Key][]byte{}}
	doc := func(optimize int) string {
		t.Helper()
		frozenMu.Lock()
		saved := frozenUnits
		frozenUnits = map[unitKey]frozenUnit{}
		frozenMu.Unlock()
		defer func() {
			frozenMu.Lock()
			frozenUnits = saved
			frozenMu.Unlock()
		}()
		prog := fmt.Sprintf("stat = __import__('st' + 'at')\nopen(%q, 'w').write(str(stat.__doc__ is None))\n", out)
		art, err := compiler.Compile(prog, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		r, err := New(art, Options{MaxStack: 1 << 20, Host: hostos.Real(), Config: Config{Flags: Flags{Optimize: optimize}}, UnitStore: st})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, step := range []struct {
		optimize int
		want     string
	}{{2, "True"}, {0, "False"}, {2, "True"}, {1, "False"}} {
		if got := doc(step.optimize); got != step.want {
			t.Errorf("-O level %d after a cached run: stat.__doc__ is None = %s, want %s", step.optimize, got, step.want)
		}
	}
}

// The cached form of a module's code loads back as the code the compiler made, for every frozen module.
func TestCodeCacheRoundTrip(t *testing.T) {
	for _, name := range stdlib.FrozenNames() {
		src, ok := stdlib.FrozenSource(name)
		if !ok {
			continue
		}
		file := "<frozen " + name + ">"
		art, err := compiler.CompileUnitWith(src, file, compiler.ModeExec, name, 0, parser.Options{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		blob, err := warpfile.EncodeCode(art)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := warpfile.DecodeCode(blob)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !reflect.DeepEqual(art, got) {
			t.Errorf("%s: the cached code differs from the compiled", name)
		}
	}
}

// The cache of a read-only source stays writable by its owner, as SourceLoader's _calc_mode makes it.
func TestCodeCacheModeOfReadOnlySource(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", cache)
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	src := filepath.Join(dir, "modx.py")
	if err := os.WriteFile(src, []byte(fmt.Sprintf("open(%q, 'w').write('ok')\n", out)), 0o444); err != nil {
		t.Fatal(err)
	}
	importWith(t, dir, out, false)
	m, err := filepath.Glob(filepath.Join(dir, "__pycache__", "modx.*.pyc"))
	if err != nil || len(m) != 1 {
		t.Fatalf("cached files %v, %v", m, err)
	}
	st, err := os.Stat(m[0])
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm()&0o200 == 0 {
		t.Errorf("cache of a 0444 source has mode %v, want it owner-writable", st.Mode().Perm())
	}
}

// TestCheckHashBasedPycs: a checked hash-based .pyc whose hash does not match its source is
// compiled again and rewritten, unless _imp.check_hash_based_pycs is "never"; the mode is what
// _imp reports.
func TestCheckHashBasedPycs(t *testing.T) {
	prefix := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")
	run := func(mode string) {
		t.Helper()
		withoutFrozenUnits(func() {
			prog := fmt.Sprintf("import sys, _imp\nsys.pycache_prefix = %q\nimport colorsys\nopen(%q, 'w').write(_imp.check_hash_based_pycs)\n", prefix, out)
			art, err := compiler.Compile(prog, "t.py")
			if err != nil {
				t.Fatal(err)
			}
			r, err := New(art, Options{MaxStack: 1 << 20, Host: hostos.Real(), Config: Config{CheckHashPycs: mode}})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Run(); err != nil {
				t.Fatal(err)
			}
			want := mode
			if want == "" {
				want = "default"
			}
			if b, err := os.ReadFile(out); err != nil || string(b) != want {
				t.Fatalf("_imp.check_hash_based_pycs = %q (%v), want %q", b, err, want)
			}
		})
	}
	run("")
	var pycs []string
	filepath.WalkDir(prefix, func(p string, d os.DirEntry, err error) error {
		if err == nil && filepath.Ext(p) == ".pyc" && strings.HasPrefix(filepath.Base(p), "colorsys.") {
			pycs = append(pycs, p)
		}
		return nil
	})
	if len(pycs) != 1 {
		t.Fatalf("colorsys .pyc under the prefix: %v", pycs)
	}
	tamper := func() {
		b, err := os.ReadFile(pycs[0])
		if err != nil {
			t.Fatal(err)
		}
		b[8] ^= 0xff
		if err := os.WriteFile(pycs[0], b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tampered := func() bool {
		b, err := os.ReadFile(pycs[0])
		if err != nil {
			t.Fatal(err)
		}
		return binary.LittleEndian.Uint32(b[4:]) == pycHashBased|pycCheckHash && b[8] != byte(sipHash13(defaultRawMagic(), 0, []byte(mustSource(t, "colorsys"))))
	}
	tamper()
	run("never")
	if !tampered() {
		t.Error("never: the .pyc was checked and rewritten")
	}
	run("always")
	if tampered() {
		t.Error("always: the mismatched .pyc was kept")
	}
	tamper()
	run("")
	if tampered() {
		t.Error("default: the mismatched checked .pyc was kept")
	}
}

func mustSource(t *testing.T, name string) string {
	t.Helper()
	src, ok := stdlib.Source(name)
	if !ok {
		t.Fatalf("no source for %s", name)
	}
	return src
}

func defaultRawMagic() uint64 {
	m := pycMagic()
	return uint64(binary.LittleEndian.Uint32([]byte{byte(m), byte(m >> 8), '\r', '\n'}))
}
