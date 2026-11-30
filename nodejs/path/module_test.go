package path_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/path"
)

// normalize, isAbsolute, dirname, basename (with suffixes), extname, parse, format and
// toNamespacedPath over ~80 edge-case strings; join, resolve and relative over Node's own test
// tables; format(parse(p)) round trips; the argument errors. Each for posix and win32.
// path.node.txt is node's output on linux, where the default export is posix.
func TestPathAgainstNode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("path.node.txt was recorded where the default export is path.posix")
	}
	nodetest.Check(t, "testdata/path.js", nil)
}

// The namespaces' keys, names, lengths and attributes; code units (lone surrogates, pairs split by
// a suffix); win32.relative's case folding; a patched process.cwd; and how ERR_INVALID_ARG_TYPE
// describes every kind of value.
func TestPathShapeAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/shape.js", nil) }

// path.matchesGlob on both flavors over minimatch's corners: globstars, classes, extglobs, braces,
// dots, escapes, drives and UNC roots.
func TestMatchesGlobAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/glob.js", nil) }
