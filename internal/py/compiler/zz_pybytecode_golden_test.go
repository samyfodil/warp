package compiler_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/warpfile"
)

const pyGoldenFile = "testdata/pybytecode.golden"

// TestPyBytecodeGolden is the tripwire behind compiler.Generation: it compiles the standard library,
// which stays CPython's v3.12.3 files, hashes the artifacts as a .pyc stores them, and
// testdata/pybytecode.golden records that hash beside the .pyc stamp it was taken under: the Python
// compiler's generation, the container format version and the bytecode fingerprint (pycStamp). A
// hash that moved under the same stamp is a .pyc whose content changed without its cache tag saying so.
func TestPyBytecodeGolden(t *testing.T) {
	var paths []string
	err := filepath.WalkDir("../stdlib", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".py") {
			paths = append(paths, filepath.ToSlash(path))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(h, "%s\n", path)
		art, err := compiler.CompileUnitOpt(string(src), path, compiler.ModeExec, "", 0)
		if err != nil {
			fmt.Fprintf(h, "error: %v\n", err)
			continue
		}
		data, err := warpfile.EncodeCode(art)
		if err != nil {
			t.Fatal(err)
		}
		h.Write(data)
	}
	gen := fmt.Sprintf("%d/%d/%016x", compiler.Generation, warpfile.Version, bytecode.BuildFingerprint())
	hash := hex.EncodeToString(h.Sum(nil)[:16])
	t.Logf("%d modules; stamp %s, hash %s", len(paths), gen, hash)
	golden, _ := os.ReadFile(pyGoldenFile)
	regenerate := os.Getenv("ZZ_PYBYTECODE_GOLDEN") == "1"
	f := strings.Fields(string(golden))
	switch {
	case len(f) == 2 && f[0] == gen && f[1] == hash:
		return
	case len(f) == 2 && f[0] == gen:
		t.Fatalf("the Python compiler's output changed but the .pyc stamp did not (%s): a .pyc the previous "+
			"build wrote would load into this one.\nBump Generation in internal/py/compiler/generation.go, then "+
			"regenerate the golden:\n\tZZ_PYBYTECODE_GOLDEN=1 go test ./internal/py/compiler -run TestPyBytecodeGolden\n"+
			"(hash %s, golden %s)", gen, hash, f[1])
	case !regenerate:
		t.Fatalf("%s is stale or missing (stamp %s). Regenerate it:\n"+
			"\tZZ_PYBYTECODE_GOLDEN=1 go test ./internal/py/compiler -run TestPyBytecodeGolden", pyGoldenFile, gen)
	}
	if err := os.WriteFile(pyGoldenFile, []byte(gen+" "+hash+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s", pyGoldenFile)
}
