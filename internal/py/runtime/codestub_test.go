package runtime

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/unitcache"
	"github.com/samyfodil/warp/internal/value"
)

// runWithStore runs prog in a new runtime with the unit store st (none when nil).
func runWithStore(t *testing.T, prog string, st unitcache.Store) {
	t.Helper()
	art, err := compiler.Compile(prog, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{MaxStack: 1 << 20, Host: hostos.Real(), UnitStore: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
}

// TestUserModuleStub: with a unit store, an imported module's .pyc is a stub naming its unit in the
// store, written after the unit; the next runtime runs the unit the stub names without compiling;
// a stub whose unit is gone is compiled again and its unit written, the stub kept when it names the
// same unit; marshal.loads of a stub is the unit's code while the store holds it.
func TestUserModuleStub(t *testing.T) {
	dir := t.TempDir()
	st := unitcache.Open(hostos.Real(), t.TempDir())
	out := filepath.Join(dir, "out")
	src := filepath.Join(dir, "modx.py")
	write := func(x int, at time.Time) {
		body := fmt.Sprintf("X = %d\nopen(%q, 'w').write(str(X))\n", x, out)
		if err := os.WriteFile(src, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(src, at, at)
	}
	pyc := func() (string, []byte) {
		m, err := filepath.Glob(filepath.Join(dir, "__pycache__", "modx.*.pyc"))
		if err != nil || len(m) != 1 {
			t.Fatalf("cached files %v, %v", m, err)
		}
		b, err := os.ReadFile(m[0])
		if err != nil {
			t.Fatal(err)
		}
		return m[0], b
	}
	units := func() []string {
		m, err := filepath.Glob(filepath.Join(st.Root(), "*.unit"))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	mtime := time.Unix(1_700_000_000, 0)
	write(1, mtime)
	if got := importWithStore(t, dir, out, false, st); got != "1" {
		t.Fatalf("first import: X = %q", got)
	}
	_, b := pyc()
	if len(b) < pycHeader+33 || b[pycHeader] != 'C' {
		t.Fatalf("the .pyc is not a stub: %d bytes, type %q", len(b), b[pycHeader:pycHeader+1])
	}
	unit := filepath.Join(st.Root(), hex.EncodeToString(b[pycHeader+1:pycHeader+33])+".unit")
	if _, err := os.Stat(unit); err != nil {
		t.Fatalf("the stub names no unit on disk: %v (units %v)", err, units())
	}

	// Same size and mtime: the unit the stub names runs.
	write(2, mtime)
	if got := importWithStore(t, dir, out, false, st); got != "1" {
		t.Errorf("stub hit: ran X = %s, want the cached 1", got)
	}

	// A dangling stub with a changed source: compiled again, unit and stub written for it.
	later := mtime.Add(time.Hour)
	write(3, later)
	for _, u := range units() {
		os.Remove(u)
	}
	if got := importWithStore(t, dir, out, false, st); got != "3" {
		t.Errorf("dangling stub: ran X = %s, want 3", got)
	}
	path, b3 := pyc()
	unit = filepath.Join(st.Root(), hex.EncodeToString(b3[pycHeader+1:pycHeader+33])+".unit")
	if _, err := os.Stat(unit); err != nil {
		t.Fatalf("rewritten stub names no unit: %v", err)
	}

	// A dangling stub naming the unit compiled: only the unit is written.
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(unit)
	if got := importWithStore(t, dir, out, false, st); got != "3" {
		t.Errorf("dangling stub, same source: ran X = %s, want 3", got)
	}
	if _, err := os.Stat(unit); err != nil {
		t.Errorf("unit not written again: %v", err)
	}
	if after, err := os.Stat(path); err != nil || !os.SameFile(before, after) {
		t.Errorf("stub naming the compiled unit was rewritten (%v)", err)
	}

	// marshal.loads of the stub's payload is the module's code.
	res := filepath.Join(dir, "res")
	prog := fmt.Sprintf(`import marshal
data = open(%q, 'rb').read()[16:]
try:
    exec(marshal.loads(data), {})
    r = 'ok'
except ValueError as e:
    r = 'ValueError: ' + str(e)
open(%q, 'w').write(r)
`, path, res)
	runWithStore(t, prog, st)
	if b, err := os.ReadFile(res); err != nil || string(b) != "ok" {
		t.Errorf("marshal.loads(stub) with the store: %q, %v", b, err)
	}
	if b, err := os.ReadFile(out); err != nil || string(b) != "3" {
		t.Errorf("marshal.loads(stub) ran X = %q, %v; want 3", b, err)
	}
	// Without a store the stub's code is compiled again from the source it was compiled from, and
	// refused once the source changed.
	os.Remove(out)
	stub, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	runWithStore(t, prog, nil)
	if b, err := os.ReadFile(res); err != nil || string(b) != "ok" {
		t.Errorf("marshal.loads(stub) without a store: %q, %v", b, err)
	}
	if b, err := os.ReadFile(out); err != nil || string(b) != "3" {
		t.Errorf("marshal.loads(stub) without a store ran X = %q, %v; want 3", b, err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != string(stub) {
		t.Errorf("marshal.loads(stub) rewrote the .pyc (%v)", err)
	}
	srcNow, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, append(srcNow, "Y = 1\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	runWithStore(t, prog, nil)
	if b, err := os.ReadFile(res); err != nil || string(b) != "ValueError: bad marshal data (code unit not in the compile cache)" {
		t.Errorf("marshal.loads(stub) of a changed source without a store: %q, %v", b, err)
	}
	if err := os.WriteFile(src, srcNow, 0o644); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(src, later, later)

	// No store: the import replaces the stub with a full unit.
	if got := importWithStore(t, dir, out, false, nil); got != "3" {
		t.Errorf("no store: ran X = %s, want 3", got)
	}
	if _, b := pyc(); b[pycHeader]&^0x80 != 'c' {
		t.Errorf("no store: .pyc type %q, want a full unit", b[pycHeader:pycHeader+1])
	}
}

// TestPyCompileOutputLoads: what py_compile writes (a full unit with no package, compiled for
// another file name with -d) is what the import runs, reporting the file it was loaded from.
func TestPyCompileOutputLoads(t *testing.T) {
	for _, store := range []bool{false, true} {
		dir := t.TempDir()
		var st unitcache.Store
		if store {
			st = unitcache.Open(hostos.Real(), t.TempDir())
		}
		out := filepath.Join(dir, "out")
		src := filepath.Join(dir, "modx.py")
		write := func(x int) {
			body := fmt.Sprintf("X = %d\nopen(%q, 'w').write(str(X) + ' ' + __file__ + ' ' + (lambda: 0).__code__.co_filename)\n", x, out)
			if err := os.WriteFile(src, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			at := time.Unix(1_700_000_000, 0)
			os.Chtimes(src, at, at)
		}
		write(1)
		runWithStore(t, fmt.Sprintf("import py_compile\npy_compile.compile(%q, dfile='elsewhere.py', doraise=True)\n", src), st)
		write(2)
		got := importWithStore(t, dir, out, false, st)
		if want := fmt.Sprintf("1 %s %s", src, src); got != want {
			t.Errorf("store %v: import after py_compile wrote %q, want %q", store, got, want)
		}
	}
}

// TestFixCoFilename: _imp._fix_co_filename makes a code object, the code objects of its unit made
// already and the ones made later report the path given.
func TestFixCoFilename(t *testing.T) {
	res := filepath.Join(t.TempDir(), "res")
	runWithStore(t, fmt.Sprintf(`import _imp, marshal
c = marshal.loads(marshal.dumps(compile("def f(): pass\ng = lambda: 0\n", "old.py", "exec")))
_imp._fix_co_filename(c, "new.py")
ns = {}
exec(c, ns)
open(%q, 'w').write(' '.join([c.co_filename, ns['f'].__code__.co_filename, ns['g'].__code__.co_filename]))
`, res), nil)
	if b, err := os.ReadFile(res); err != nil || string(b) != "new.py new.py new.py" {
		t.Errorf("co_filename after _fix_co_filename: %q, %v", b, err)
	}
}

// TestBadPycPayload: a current .pyc whose payload is no code fails the import as CPython's
// SourceLoader fails it (probed on the 3.12.3 build), not compiled again, nor run from the unit the
// first import compiled from the same source, which the old module keeps alive.
func TestBadPycPayload(t *testing.T) {
	dir := t.TempDir()
	res := filepath.Join(dir, "res")
	runWithStore(t, fmt.Sprintf(`import sys, os, glob, importlib, marshal
d = %q
open(os.path.join(d, 'modq.py'), 'w').write('X = 1\ndef f():\n    return X\n')
sys.path.insert(0, d)
import modq
pyc = glob.glob(os.path.join(d, '__pycache__', 'modq.*.pyc'))[0]
head = open(pyc, 'rb').read()[:16]
res, kept = [], []
for payload in [b'', b'\x00', marshal.dumps(5), b'\xe3\x05']:
    open(pyc, 'wb').write(head + payload)
    kept.append(sys.modules.pop('modq', None))
    importlib.invalidate_caches()
    try:
        import modq
        res.append('ok %%d' %% modq.X)
    except Exception as e:
        res.append('%%s: %%s name=%%s path=%%s' %% (type(e).__name__, str(e).replace(repr(pyc), repr('PYC')), getattr(e, 'name', None), getattr(e, 'path', None) == pyc))
open(%q, 'w').write('|'.join(res))
`, dir, res), nil)
	want := "EOFError: EOF read where object expected name=None path=False|" +
		"ValueError: bad marshal data (unknown type code) name=None path=False|" +
		"ImportError: Non-code object in 'PYC' name=modq path=True|" +
		"EOFError: marshal data too short name=None path=False"
	if b, err := os.ReadFile(res); err != nil || string(b) != want {
		t.Errorf("imports from bad payloads:\n got %q, %v\nwant %q", b, err, want)
	}
}

// TestCacheTag: the import caches under sys.implementation.cache_tag, and caches nothing when it
// is None, as cache_from_source raises NotImplementedError then.
func TestCacheTag(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "modt.py"), []byte("X = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	prog := fmt.Sprintf(`import sys
sys.path.insert(0, %q)
sys.implementation.cache_tag = %s
import modt
`, dir, "%s")
	runWithStore(t, fmt.Sprintf(prog, "None"), nil)
	if m, _ := filepath.Glob(filepath.Join(dir, "__pycache__", "*")); len(m) != 0 {
		t.Errorf("cache_tag None: cached %v", m)
	}
	runWithStore(t, fmt.Sprintf(prog, "'mytag-1'"), nil)
	if _, err := os.Stat(filepath.Join(dir, "__pycache__", "modt.mytag-1.pyc")); err != nil {
		t.Errorf("cache_tag 'mytag-1': %v", err)
	}
}

// TestHashBasedPyCompile: a hash-based .pyc py_compile writes is run without reading the source
// when unchecked, and only while the source's hash matches when checked.
func TestHashBasedPyCompile(t *testing.T) {
	for _, tc := range []struct {
		mode, want string
	}{{"UNCHECKED_HASH", "1"}, {"CHECKED_HASH", "22"}} {
		dir := t.TempDir()
		out := filepath.Join(dir, "out")
		src := filepath.Join(dir, "modx.py")
		write := func(x int) {
			if err := os.WriteFile(src, []byte(fmt.Sprintf("X = %d\nopen(%q, 'w').write(str(X))\n", x, out)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write(1)
		runWithStore(t, fmt.Sprintf("import py_compile\npy_compile.compile(%q, doraise=True, invalidation_mode=py_compile.PycInvalidationMode.%s)\n", src, tc.mode), nil)
		write(22)
		if got := importWith(t, dir, out, false); got != tc.want {
			t.Errorf("%s: ran X = %s, want %s", tc.mode, got, tc.want)
		}
	}
}

// TestDanglingStubImportlib: importlib's SourceLoader passes a current stub to marshal.loads; when
// the unit it names is gone from the store, or there is no store, the module is compiled again from
// its source, as the import statement does, and a source that no longer compiles to the unit is
// still refused.
func TestDanglingStubImportlib(t *testing.T) {
	for _, keep := range []bool{true, false} {
		dir := t.TempDir()
		st := unitcache.Open(hostos.Real(), t.TempDir())
		out := filepath.Join(dir, "out")
		src := filepath.Join(dir, "mody.py")
		if err := os.WriteFile(src, []byte(fmt.Sprintf("open(%q, 'w').write('ran')\n", out)), 0o644); err != nil {
			t.Fatal(err)
		}
		runWithStore(t, fmt.Sprintf("import sys\nsys.path.insert(0, %q)\nimport mody\n", dir), st)
		m, err := filepath.Glob(filepath.Join(st.Root(), "*.unit"))
		if err != nil || len(m) == 0 {
			t.Fatalf("no unit written: %v %v", m, err)
		}
		for _, f := range m {
			os.Remove(f)
		}
		os.Remove(out)
		var with unitcache.Store
		if keep {
			with = st
		}
		runWithStore(t, fmt.Sprintf("import sys, importlib\nsys.path.insert(0, %q)\nimportlib.import_module('mody')\n", dir), with)
		if b, err := os.ReadFile(out); err != nil || string(b) != "ran" {
			t.Fatalf("store %v: importlib.import_module of a dangling stub did not run the module: %q %v", keep, b, err)
		}
	}
}

// TestUnwritableUnitStore: when the unit store cannot be written (a file in its directory's place;
// a read-only directory, where the system refuses to create files in one), the module's .pyc is the
// full unit.
func TestUnwritableUnitStore(t *testing.T) {
	for _, how := range []string{"file", "read-only"} {
		t.Run(how, func(t *testing.T) {
			dir := t.TempDir()
			root := filepath.Join(t.TempDir(), "store")
			switch how {
			case "file":
				if err := os.WriteFile(root, nil, 0o644); err != nil {
					t.Fatal(err)
				}
			case "read-only":
				if goruntime.GOOS == "windows" || os.Getuid() == 0 {
					t.Skip("the system lets this process create files in a read-only directory")
				}
				if err := os.Mkdir(root, 0o555); err != nil {
					t.Fatal(err)
				}
				defer os.Chmod(root, 0o755)
			}
			st := unitcache.Open(hostos.Real(), root)
			if err := os.WriteFile(filepath.Join(dir, "modz.py"), []byte("Z = 1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			runWithStore(t, fmt.Sprintf("import sys\nsys.path.insert(0, %q)\nimport modz\n", dir), st)
			m, err := filepath.Glob(filepath.Join(dir, "__pycache__", "modz.*.pyc"))
			if err != nil || len(m) != 1 {
				t.Fatalf("cached files %v, %v", m, err)
			}
			b, err := os.ReadFile(m[0])
			if err != nil || len(b) <= pycHeader || b[pycHeader]&^0x80 != 'c' {
				t.Fatalf("the .pyc is not a full unit: %d bytes, %v", len(b), err)
			}
		})
	}
}

// runOut runs prog with the unit store st and returns what it wrote to out.
func runOut(t *testing.T, prog, out string, st unitcache.Store) string {
	t.Helper()
	os.Remove(out)
	runWithStore(t, prog, st)
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestImportlibStub: with a unit store, a module importlib's SourceLoader.get_code compiles leaves
// a stub, as the import statement does, and the next runtime runs the unit it names; a loader's own
// set_data is given the stub; _cache_bytecode given data that is not the .pyc of the unit compile()
// last compiled from the file writes it as it is; without a store the .pyc is the full unit.
func TestImportlibStub(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	st := unitcache.Open(hostos.Real(), t.TempDir())
	for _, m := range []string{"modi", "modj", "modk"} {
		if err := os.WriteFile(filepath.Join(dir, m+".py"), []byte(fmt.Sprintf("X = %q\nopen(%q, 'a').write(X)\n", m, out)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	head := fmt.Sprintf("import sys, importlib, importlib.util, importlib.machinery\nsys.path.insert(0, %q)\nout = %q\n", dir, out)
	kind := head + "importlib.import_module('modi')\nopen(out, 'a').write(' ' + chr(open(importlib.util.cache_from_source(sys.modules['modi'].__file__), 'rb').read()[16] & 0x7f))\n"
	if got := runOut(t, kind, out, st); got != "modi C" {
		t.Fatalf("importlib.import_module: %q, want a stub", got)
	}
	if got := runOut(t, kind, out, st); got != "modi C" {
		t.Fatalf("from the stub: %q", got)
	}
	own := head + `
log = []
class L(importlib.machinery.SourceFileLoader):
    def set_data(self, path, data, *, _mode=0o666):
        log.append(chr(data[16] & 0x7f))
        super().set_data(path, data, _mode=_mode)
src = importlib.util.find_spec('modj').origin
ld = L('modj', src)
ld.exec_module(importlib.util.module_from_spec(importlib.util.spec_from_loader('modj', ld)))
open(out, 'a').write(' ' + ''.join(log))
`
	if got := runOut(t, own, out, st); got != "modj C" {
		t.Fatalf("subclass set_data: %q, want the stub", got)
	}
	direct := head + `
from importlib._bootstrap_external import _code_to_timestamp_pyc
src = importlib.util.find_spec('modk').origin
pyc = importlib.util.cache_from_source(src)
ld = importlib.machinery.SourceFileLoader('modk', src)
a = compile(open(src).read(), src, 'exec')
b = compile('X = 2', src + 'x', 'exec')
other = _code_to_timestamp_pyc(b, 0, 0)
ld._cache_bytecode(src, pyc, other)
res = [open(pyc, 'rb').read() == bytes(other)]
ld._cache_bytecode(src, pyc, _code_to_timestamp_pyc(a, 0, 0))
res.append(chr(open(pyc, 'rb').read()[16] & 0x7f))
open(out, 'a').write(repr(res))
`
	if got := runOut(t, direct, out, st); got != "[True, 'C']" {
		t.Fatalf("_cache_bytecode: %q", got)
	}
	os.RemoveAll(filepath.Join(dir, "__pycache__"))
	if got := runOut(t, kind, out, nil); got != "modi c" {
		t.Fatalf("no store: %q, want the full unit", got)
	}
}

// TestHashPycRewrite: a stale hash-based .pyc is written again hash-based with its check_source
// flag, on the import statement's path and importlib's, as CPython's SourceLoader writes it, and
// _imp.check_hash_based_pycs is read when the module is imported; with a store the .pyc is a stub.
func TestHashPycRewrite(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	st := unitcache.Open(hostos.Real(), t.TempDir())
	prog := fmt.Sprintf(`import sys, os, _imp, importlib, importlib.util, py_compile
from importlib._bootstrap_external import _RAW_MAGIC_NUMBER
d = %q
sys.path.insert(0, d)
res = []
for how in ("stmt", "importlib"):
    for mode, check in (("CHECKED_HASH", "default"), ("UNCHECKED_HASH", "always")):
        name = "modh_%%s_%%s" %% (how, mode.lower())
        src = os.path.join(d, name + ".py")
        open(src, "w").write("X = 1\n")
        py_compile.compile(src, doraise=True, invalidation_mode=getattr(py_compile.PycInvalidationMode, mode))
        open(src, "w").write("X = 2\n")
        importlib.invalidate_caches()
        _imp.check_hash_based_pycs = check
        if how == "stmt":
            exec("import " + name)
        else:
            importlib.import_module(name)
        data = open(importlib.util.cache_from_source(src), "rb").read()
        res.append((sys.modules[name].X, int.from_bytes(data[4:8], "little"), data[8:16] == _imp.source_hash(_RAW_MAGIC_NUMBER, open(src, "rb").read()), chr(data[16] & 0x7f)))
        _imp.check_hash_based_pycs = "default"
open(%q, "w").write(repr(res))
`, dir, out)
	want := "[(2, 3, True, 'C'), (2, 1, True, 'C'), (2, 3, True, 'C'), (2, 1, True, 'C')]"
	if got := runOut(t, prog, out, st); got != want {
		t.Fatalf("got %s\nwant %s (CPython 3.12.3: X, flags and hash the same)", got, want)
	}
}

// TestLiveConstBound: a live constant past the objects that came with its unit is refused, by
// marshal.loads as bad marshal data, and by a runtime loading the artifact.
func TestLiveConstBound(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	prog := fmt.Sprintf(`import marshal, ast
t = ast.parse("x = 1")
t.body[0].value = ast.Constant(value=(1, "two", 3.0))
co = compile(ast.fix_missing_locations(t), "<ast>", "exec")
d = marshal.dumps(co)
n = int.from_bytes(d[1:5], "little")
ns = {}
exec(marshal.loads(d), ns)
res = [ns["x"]]
try:
    marshal.loads(d[:9 + n] + (0).to_bytes(4, "little"))
    res.append("loaded")
except ValueError as e:
    res.append(str(e))
open(%q, "w").write(repr(res))
`, out)
	if got := runOut(t, prog, out, nil); got != "[(1, 'two', 3.0), 'bad marshal data (code constants out of range)']" {
		t.Fatalf("got %s", got)
	}
	art, err := compiler.Compile("x = 1\n", "t.py")
	if err != nil {
		t.Fatal(err)
	}
	art.Constants = append(art.Constants, value.Value{Kind: model.KLiveConst, Payload: 0})
	if _, err := New(art, Options{MaxStack: 1 << 20}); err == nil {
		t.Fatal("a live constant with no live objects loaded")
	}
}
