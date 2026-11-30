package js

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/unitcache"
)

// TestCompileCacheDir: a Runtime with the cache runs CompileFunction units from it, and its units
// are in the build's subdirectory of the directory named, written by Close.
func TestCompileCacheDir(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 2; i++ {
		r, err := New(WithCompileCache(dir))
		if err != nil {
			t.Fatal(err)
		}
		fn, err := r.CompileFunction(Value{}, "return a * 6", ScriptOrigin{Name: "cc.js"}, []string{"a"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		v, err := fn.Call(Value{}, must(t)(r.ToValue(7)))
		if err != nil || v.String() != "42" {
			t.Fatalf("run %d: %v %v", i, v, err)
		}
		r.Close()
	}
	entries, err := os.ReadDir(unitcache.Open(hostos.Real(), dir).Root())
	if err != nil || len(entries) < 1 {
		t.Fatalf("the CompileFunction unit was not kept: %v %v", entries, err)
	}
}

// TestOriginCompileCache: a compile whose ScriptOrigin names a CompileCache keeps its unit there and
// not in the runtime's; one that names none keeps it in the runtime's.
func TestOriginCompileCache(t *testing.T) {
	own, other := t.TempDir(), t.TempDir()
	r, err := New(WithCompileCache(own), WithHost(hostos.Real()))
	if err != nil {
		t.Fatal(err)
	}
	cc, err := r.OpenCompileCache(other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CompileFunction(Value{}, "return 1", ScriptOrigin{Name: "a.js", CompileCache: cc}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CompileFunction(Value{}, "return 2", ScriptOrigin{Name: "b.js"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	r.Close()
	count := func(dir string) int {
		m, err := filepath.Glob(filepath.Join(dir, "*", "*.unit"))
		if err != nil {
			t.Fatal(err)
		}
		return len(m)
	}
	if n := count(other); n != 1 {
		t.Errorf("the origin's cache has %d units, want 1", n)
	}
	if n := count(own); n != 1 {
		t.Errorf("the runtime's cache has %d units, want 1", n)
	}
}
