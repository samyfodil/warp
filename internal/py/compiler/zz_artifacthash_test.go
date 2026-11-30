package compiler_test

import (
	"crypto/sha256"
	"encoding/hex"
	"github.com/samyfodil/warp/internal/bytecode"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/warpfile"
)

// TestZZArtifactHashes writes, to the file ZZ_HASHES names, a hash of the artifact every stdlib
// module and runtime test program compiles to, in exec, single and -O modes: a refactor of the
// parser or compiler that must not change the bytecode compares the files before and after.
func TestZZArtifactHashes(t *testing.T) {
	out := os.Getenv("ZZ_HASHES")
	if out == "" {
		t.Skip("set ZZ_HASHES")
	}
	var lines []string
	for _, root := range []string{"../stdlib", "../runtime/testdata"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".py") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range []struct {
				name string
				mode compiler.Mode
				opt  int
			}{{"exec", compiler.ModeExec, 0}, {"single", compiler.ModeSingle, 0}, {"O2", compiler.ModeExec, 2}} {
				art, err := compiler.CompileUnitOpt(string(src), path, m.mode, "", m.opt)
				var sum string
				if err != nil {
					sum = "error: " + err.Error()
				} else {
					data, err := warpfile.EncodeCode(art)
					if err != nil {
						sum = "encode: " + err.Error()
					} else {
						h := sha256.Sum256(data)
						sum = hex.EncodeToString(h[:8])
					}
				}
				if dis := os.Getenv("ZZ_DIS"); dis != "" && strings.HasSuffix(path, dis) && art != nil && m.name == "exec" {
					lines = append(lines, path+" dis\n"+bytecode.Disassemble(art))
				}
				lines = append(lines, path+" "+m.name+" "+sum)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(lines)
	if err := os.WriteFile(out, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d artifacts", len(lines))
}
