package runtime

import (
	"os"
	"runtime/pprof"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestZZPyProf runs the Python file ZZ_PYFILE under the CPU profiler, writing ZZ_PYPROF.
func TestZZPyProf(t *testing.T) {
	file, out := os.Getenv("ZZ_PYFILE"), os.Getenv("ZZ_PYPROF")
	if file == "" || out == "" {
		t.Skip("set ZZ_PYFILE and ZZ_PYPROF")
	}
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(string(src), file)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := New(art, Options{Out: os.Stdout, Config: Config{Argv: []string{file, os.Getenv("ZZ_PYARG")}}})
	if err != nil {
		t.Fatal(err)
	}
	pprof.StartCPUProfile(f)
	start := time.Now()
	err = r.Run()
	pprof.StopCPUProfile()
	t.Logf("%v, err %v", time.Since(start), err)
}
