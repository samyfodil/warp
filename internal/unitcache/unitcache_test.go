package unitcache

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sync"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/warpfile"
)

// TestKeyFields: changing any one field of a Spec, or an option, changes its key; equal specs
// share one.
func TestKeyFields(t *testing.T) {
	base := Spec{Lang: bytecode.LangPy, Name: "m.py", Source: "x = 1\n", Options: new(Options).Num(1).Str("pkg").Bool(true).Bytes()}
	variants := map[string]Spec{
		"lang":    {Lang: bytecode.LangJS, Name: base.Name, Source: base.Source, Options: base.Options},
		"name":    {Lang: base.Lang, Name: "n.py", Source: base.Source, Options: base.Options},
		"source":  {Lang: base.Lang, Name: base.Name, Source: "x = 2\n", Options: base.Options},
		"num":     {Lang: base.Lang, Name: base.Name, Source: base.Source, Options: new(Options).Num(2).Str("pkg").Bool(true).Bytes()},
		"str":     {Lang: base.Lang, Name: base.Name, Source: base.Source, Options: new(Options).Num(1).Str("pkh").Bool(true).Bytes()},
		"bool":    {Lang: base.Lang, Name: base.Name, Source: base.Source, Options: new(Options).Num(1).Str("pkg").Bool(false).Bytes()},
		"framing": {Lang: base.Lang, Name: "m.pyx = 1\n", Source: "", Options: base.Options},
	}
	again := base
	again.Options = append([]byte(nil), base.Options...)
	if base.Key() != again.Key() {
		t.Fatal("equal specs have different keys")
	}
	for name, v := range variants {
		if v.Key() == base.Key() {
			t.Errorf("%s: same key", name)
		}
	}
}

func pyUnit(t *testing.T, src, file string) *bytecode.Artifact {
	t.Helper()
	a, err := compiler.CompileUnit(src, file, compiler.ModeExec, "")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

type mapStore map[Key][]byte

func (m mapStore) Get(k Key) []byte    { return m[k] }
func (m mapStore) Put(k Key, b []byte) { m[k] = b }

// TestLoad: a saved unit loads back for its spec; a damaged one, one of another language and one
// of another source do not.
func TestLoad(t *testing.T) {
	st := mapStore{}
	s := Spec{Lang: bytecode.LangPy, Name: "m.py", Source: "x = 1\n"}
	Save(st, s, pyUnit(t, s.Source, s.Name))
	if a := Load(st, s); a == nil || a.SourceName != "m.py" {
		t.Fatalf("saved unit not loaded: %v", a)
	}
	other := pyUnit(t, "x = 2\n", "m.py")
	b, err := warpfile.EncodeCode(other)
	if err != nil {
		t.Fatal(err)
	}
	st[s.Key()] = b
	if Load(st, s) != nil {
		t.Fatal("a unit of another source loaded")
	}
	js := s
	js.Lang = bytecode.LangJS
	st[js.Key()] = st[s.Key()]
	other.Source = s.Source
	b, _ = warpfile.EncodeCode(other)
	st[js.Key()] = b
	if Load(st, js) != nil {
		t.Fatal("a Python unit loaded as JS")
	}
	st[s.Key()] = b
	if Load(st, s) == nil {
		t.Fatal("matching unit not loaded")
	}
	bad := append([]byte(nil), b...)
	bad[len(bad)/2] ^= 0xff
	st[s.Key()] = bad
	if Load(st, s) != nil {
		t.Fatal("a damaged unit loaded")
	}
	st[s.Key()] = []byte("garbage")
	if Load(st, s) != nil {
		t.Fatal("garbage loaded")
	}
}

// TestDir: a unit put in the directory is seen before it is written and read back by a new store
// over the directory; it lives in this build's subdirectory; a stale subdirectory of another build
// is removed by the first write, with the directories an embedder keeps in it, a recent one kept;
// PutSync's unit is on disk when it returns.
func TestDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	h := hostos.Real()
	old := filepath.Join(dir, "oldbuild")
	recent := filepath.Join(dir, "recentbuild")
	for _, d := range []string{old, recent, filepath.Join(old, "wasm", "v1")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "x.unit"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stale := time.Now().Add(-StaleAge - time.Hour)
	if err := os.Chtimes(old, stale, stale); err != nil {
		t.Fatal(err)
	}
	key := Key{1, 2, 3}
	d := Open(h, dir)
	if Open(h, dir) != d || Open(hostos.Real(), dir) != d {
		t.Fatal("two Dirs over one directory")
	}
	if d.Get(key) != nil {
		t.Fatal("a unit before any put")
	}
	d.mu.Lock() // hold the writer so the unit is still pending
	d.pending[key] = []byte("unit")
	d.order = append(d.order, key)
	d.mu.Unlock()
	if got := string(d.Get(key)); got != "unit" {
		t.Fatalf("pending unit not visible: %q", got)
	}
	d.mu.Lock()
	d.writing = true
	go d.writer()
	d.mu.Unlock()
	d.Flush()
	fresh := &Dir{fs: h.FS, dir: d.dir, root: d.root, pending: map[Key][]byte{}}
	if got := string(fresh.Get(key)); got != "unit" {
		t.Fatalf("read back %q", got)
	}
	if d.Root() != filepath.Join(dir, BuildID(h)) {
		t.Fatalf("root %s", d.Root())
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("the stale build's directory survived: %v", err)
	}
	if _, err := os.Stat(recent); err != nil {
		t.Fatalf("a recent build's directory was removed: %v", err)
	}
	k2 := Key{9}
	if err := d.PutSync(k2, []byte("sync")); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(d.path(k2)); err != nil || string(b) != "sync" {
		t.Fatalf("PutSync: %q %v", b, err)
	}
	entries, _ := os.ReadDir(d.Root())
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".unit" {
			t.Fatalf("left behind %s", e.Name())
		}
	}
}

// TestDirConcurrent: Put and Get from many goroutines (run under -race), then every unit is on
// disk after Flush.
func TestDirConcurrent(t *testing.T) {
	d := Open(hostos.Real(), t.TempDir())
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				k := Key{byte(g), byte(i)}
				d.Put(k, []byte(fmt.Sprint(g, i)))
				if got := string(d.Get(k)); got != fmt.Sprint(g, i) {
					t.Errorf("get %d %d: %q", g, i, got)
				}
			}
		}()
	}
	wg.Wait()
	d.Flush()
	for g := 0; g < 8; g++ {
		for i := 0; i < 50; i++ {
			if b, err := os.ReadFile(d.path(Key{byte(g), byte(i)})); err != nil || string(b) != fmt.Sprint(g, i) {
				t.Fatalf("unit %d %d: %q %v", g, i, b, err)
			}
		}
	}
}

// TestDefaultDir: the default is warp/units in the user's cache directory.
func TestDefaultDir(t *testing.T) {
	h := hostos.Real()
	if u := UserCacheDir(h); u != "" {
		if got := DefaultDir(h); got != filepath.Join(u, "warp", "units") {
			t.Fatalf("DefaultDir %s", got)
		}
	}
	if want, err := os.UserCacheDir(); err == nil && UserCacheDir(h) != want {
		t.Fatalf("UserCacheDir %s, os says %s", UserCacheDir(h), want)
	}
}

type sealStore struct {
	mapStore
	sec []byte
}

func (s sealStore) Secret() []byte { return s.sec }

// TestSeal: a sealing store's unit loads without bytecode.Verify; bytes its seal does not cover,
// a seal made under another key or secret, and unsealed bytes do not load; a store with no secret
// has its units verified.
func TestSeal(t *testing.T) {
	s := Spec{Lang: bytecode.LangPy, Name: "m.py", Source: "x = 1\nprint(x)\n"}
	k := s.Key()
	frameless := func(regs uint16) *bytecode.Artifact {
		a := pyUnit(t, s.Source, s.Name)
		a.Funcs[0].NumRegs = regs
		return a
	}
	a := frameless(0)
	if bytecode.Verify(a) == nil {
		t.Fatal("Verify accepts a frame of no registers")
	}
	sec := bytes.Repeat([]byte{7}, secretSize)
	st := sealStore{mapStore{}, sec}
	Save(st, s, a)
	if got := Load(st, s); got == nil || got.Funcs[0].NumRegs != 0 {
		t.Fatal("a sealed unit was verified")
	}
	if got := LoadKey(st, k, bytecode.LangPy, s.Name); got == nil {
		t.Fatal("a sealed unit was verified (LoadKey)")
	}
	plain, err := warpfile.EncodeCode(a)
	if err != nil {
		t.Fatal(err)
	}
	other, err := warpfile.EncodeCode(frameless(1))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"other bytes":  append(append([]byte(nil), other...), sealOf(sec, k, plain)...),
		"other key":    append(append([]byte(nil), plain...), sealOf(sec, Spec{Lang: s.Lang, Name: "n.py", Source: s.Source}.Key(), plain)...),
		"other secret": append(append([]byte(nil), plain...), sealOf(bytes.Repeat([]byte{8}, secretSize), k, plain)...),
		"unsealed":     plain,
		"short":        plain[:sealSize-1],
	}
	for name, b := range cases {
		st.mapStore[k] = b
		if Load(st, s) != nil {
			t.Errorf("%s: loaded", name)
		}
	}
	for name, st := range map[string]Store{"no sealer": mapStore{}, "no secret": sealStore{mapStore{}, nil}} {
		Save(st, s, a)
		if Load(st, s) != nil {
			t.Errorf("%s: a unit Verify refuses loaded", name)
		}
		Save(st, s, frameless(1))
		if Load(st, s) != nil {
			t.Errorf("%s: a unit too small for its registers loaded", name)
		}
		Save(st, s, pyUnit(t, s.Source, s.Name))
		if Load(st, s) == nil {
			t.Errorf("%s: a good unit did not load", name)
		}
	}
}

// TestDirSecret: a Dir makes its secret once, as a file only its owner reads, and another Dir over
// the directory (another process) seals with the same one, so it loads the first one's units
// unverified; a Dir with no entropy and no secret file has none.
func TestDirSecret(t *testing.T) {
	dir := t.TempDir()
	h := hostos.Real()
	d := Open(h, dir)
	sec := d.Secret()
	if len(sec) != secretSize {
		t.Fatalf("secret %x", sec)
	}
	fi, err := os.Stat(filepath.Join(dir, "secret"))
	if err != nil {
		t.Fatal(err)
	}
	if goruntime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("secret file mode %v", fi.Mode().Perm())
	}
	again := &Dir{fs: h.FS, dir: d.dir, root: d.root, pending: map[Key][]byte{}}
	again.idle = sync.NewCond(&again.mu)
	if !bytes.Equal(again.Secret(), sec) {
		t.Fatal("a second Dir has another secret")
	}
	s := Spec{Lang: bytecode.LangPy, Name: "m.py", Source: "x = 1\n"}
	a := pyUnit(t, s.Source, s.Name)
	a.Funcs[0].NumRegs = 0
	if _, err := SaveSync(d, s, a); err != nil {
		t.Fatal(err)
	}
	if Load(again, s) == nil {
		t.Fatal("the second Dir did not load the first one's sealed unit unverified")
	}
	none := &Dir{fs: h.FS, dir: t.TempDir(), pending: map[Key][]byte{}}
	if none.Secret() != nil {
		t.Fatal("a Dir with no entropy made a secret")
	}
}

// TestLinked: a linked unit loads while every module its compilation asked for is answered as it
// was, found or not; a changed source, another file, a module now found or now missing, and deps
// other than the ones it was compiled with do not load it.
func TestLinked(t *testing.T) {
	s := Spec{Lang: bytecode.LangPy, Name: "main.py", Source: "import m\n"}
	a := pyUnit(t, s.Source, s.Name)
	answers := map[string]Dep{"m": DepOf("m", "X = 1\n", "/d/m.py", true), "n": DepOf("n", "", "", false)}
	lookup := func(name string) Dep { return answers[name] }
	var rec Recorder
	for _, n := range []string{"m", "n", "m"} {
		d := answers[n]
		rec.Record(n, map[string]string{"m": "X = 1\n"}[n], d.File, d.Found)
	}
	if len(rec.Deps) != 2 {
		t.Fatalf("recorded %d deps, want each name once", len(rec.Deps))
	}
	for name, st := range map[string]Store{"plain": mapStore{}, "sealed": sealStore{mapStore{}, bytes.Repeat([]byte{3}, secretSize)}} {
		SaveLinked(st, s, rec.Deps, a)
		if LoadLinked(st, s, lookup) == nil {
			t.Fatalf("%s: not loaded", name)
		}
		for what, d := range map[string]Dep{
			"source":  DepOf("m", "X = 2\n", "/d/m.py", true),
			"file":    DepOf("m", "X = 1\n", "/e/m.py", true),
			"missing": DepOf("m", "", "", false),
		} {
			answers["m"] = d
			if LoadLinked(st, s, lookup) != nil {
				t.Errorf("%s: loaded with m's %s changed", name, what)
			}
		}
		answers["m"] = DepOf("m", "X = 1\n", "/d/m.py", true)
		answers["n"] = DepOf("n", "N = 1\n", "/d/n.py", true)
		if LoadLinked(st, s, lookup) != nil {
			t.Errorf("%s: loaded with n now found", name)
		}
		answers["n"] = DepOf("n", "", "", false)
		other := s
		other.Source = "import m\nimport n\n"
		if LoadLinked(st, other, lookup) != nil {
			t.Errorf("%s: loaded for another script", name)
		}
	}
	st := sealStore{mapStore{}, bytes.Repeat([]byte{3}, secretSize)}
	SaveLinked(st, s, rec.Deps, a)
	st.mapStore[depsKey(s.Key())] = encodeDeps([]Dep{DepOf("m", "X = 1\n", "/d/m.py", true)})
	if LoadLinked(st, s, lookup) != nil {
		t.Error("the unit loaded under deps it was not compiled with")
	}
}
