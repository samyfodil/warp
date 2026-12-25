package libsrc

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestNamedScripts checks that every lib script the Go of the nodejs module names has its source
// here: libsrc.gz is not stale.
func TestNamedScripts(t *testing.T) {
	ids := IDs()
	if len(ids) < 300 {
		t.Fatalf("%d ids", len(ids))
	}
	named := regexp.MustCompile(`"node:([A-Za-z0-9_./-]+)"`)
	err := filepath.WalkDir(filepath.Join("..", ".."), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range named.FindAllStringSubmatch(string(b), -1) {
			if _, ok := Source("node:" + m[1]); !ok && slices.Contains(ids, m[1]) {
				t.Errorf("%s names node:%s, which libsrc.gz has no source of: run libsrc.gen.js", p, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestSource reads lines node's own reports quote.
func TestSource(t *testing.T) {
	for _, c := range []struct {
		script string
		line   int
		text   string
	}{
		{"node:fs", 563, "  return binding.open("},
		{"node:internal/modules/cjs/loader", 1408, "  throw err;"},
		{"node:internal/url", 819, "      href = bindingUrl.parse(input, base, true);"},
	} {
		src, ok := Source(c.script)
		if !ok {
			t.Fatalf("no source of %s", c.script)
		}
		if lines := strings.Split(src, "\n"); len(lines) < c.line || lines[c.line-1] != c.text {
			t.Errorf("%s:%d is not %q", c.script, c.line, c.text)
		}
	}
	if _, ok := Source("fs"); ok {
		t.Error(`Source("fs") without node:`)
	}
}
