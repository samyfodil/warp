package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/samyfodil/warp/internal/hot/kernels"
	"github.com/samyfodil/warp/internal/kbuild"
)

// TestUpToDate fails when the generated kernels and core builtin entries are not what the registered
// definitions make: run go generate ./internal/jitcore.
func TestUpToDate(t *testing.T) {
	files, err := kernels.Generate(kbuild.Defs())
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join("..", "..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("internal/%s is stale: run go generate ./internal/jitcore", name)
		}
	}
}

// TestDeterministic: a definition builds the same Func every time, so the generated kernels do not
// change from one go generate to the next.
func TestDeterministic(t *testing.T) {
	for _, d := range kbuild.Defs() {
		first := ""
		for range 8 {
			f, err := d.Func()
			if err != nil {
				t.Fatal(err)
			}
			if s := f.String(); first == "" {
				first = s
			} else if s != first {
				t.Fatalf("%s builds differently from one build to the next:\n%s\n---\n%s", d.Name, first, s)
			}
		}
	}
}
