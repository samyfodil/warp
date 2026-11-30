package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestGlobFiles: an -include pattern's segments are path.Match patterns, and ** spans any number of
// directories, none included.
func TestGlobFiles(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"a.json", ".next/m.json", ".next/server/p.json", ".next/server/app/x.js", "src/y.js"} {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		pattern string
		want    []string
	}{
		{".next/**", []string{".next/m.json", ".next/server/app/x.js", ".next/server/p.json"}},
		{"**/*.js", []string{".next/server/app/x.js", "src/y.js"}},
		{".next/*", []string{".next/m.json"}},
		{".next/**/*.json", []string{".next/m.json", ".next/server/p.json"}},
		{"*.json", []string{"a.json"}},
	} {
		got, err := globFiles(root, c.pattern)
		if err != nil {
			t.Fatal(err)
		}
		var rel []string
		for _, g := range got {
			r, _ := filepath.Rel(root, g)
			rel = append(rel, filepath.ToSlash(r))
		}
		if !reflect.DeepEqual(rel, c.want) {
			t.Errorf("%s: got %v, want %v", c.pattern, rel, c.want)
		}
	}
	if _, err := globFiles(root, "["); err == nil {
		t.Error("a malformed pattern was accepted")
	}
}

// TestGlobFilesMissingDir: a pattern under a directory the project lacks matches nothing.
func TestGlobFilesMissingDir(t *testing.T) {
	got, err := globFiles(t.TempDir(), "nope/**")
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}
