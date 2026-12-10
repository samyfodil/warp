package require

import (
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
)

// vlq encodes source-map mapping segments: each segment is {genCol, srcIdx, srcLine, srcCol} as
// deltas, lines separated by ";".
func vlq(lines [][][4]int) string {
	const b64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	enc := func(n int) string {
		v := n << 1
		if n < 0 {
			v = (-n << 1) | 1
		}
		var s strings.Builder
		for {
			d := v & 31
			v >>= 5
			if v > 0 {
				d |= 32
			}
			s.WriteByte(b64[d])
			if v == 0 {
				return s.String()
			}
		}
	}
	var out []string
	var prevSrc, prevLine, prevCol int
	for _, segs := range lines {
		var parts []string
		prevGen := 0
		for _, s := range segs {
			parts = append(parts, enc(s[0]-prevGen)+enc(s[1]-prevSrc)+enc(s[2]-prevLine)+enc(s[3]-prevCol))
			prevGen, prevSrc, prevLine, prevCol = s[0], s[1], s[2], s[3]
		}
		out = append(out, strings.Join(parts, ","))
	}
	return strings.Join(out, ";")
}

// The module's generated lines 2 and 4 map to m.ts lines 10 and 20 (0-based 9 and 19 in the map).
const smModule = "function f() {\n  throw new Error(\"boom\");\n}\nf();\n"

func smJSON() string {
	return `{"version":3,"file":"m.js","sourceRoot":"","sources":["m.ts"],"names":[],"mappings":"` +
		vlq([][][4]int{{}, {{0, 0, 9, 4}}, {}, {{0, 0, 19, 0}}}) + `"}`
}

func requireStack(t *testing.T, files map[string]string, native, maps bool) (string, []string) {
	t.Helper()
	enabled := SourceMapsEnabled
	SourceMapsEnabled = func(*js.Runtime) bool { return maps }
	t.Cleanup(func() { SourceMapsEnabled = enabled })
	var opts []js.Option
	if !native {
		opts = append(opts, js.WithInterpreterOnly())
	}
	vm, err := js.New(append([]js.Option{js.WithHost(hostos.Real())}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vm.Close)
	var asked []string
	r := NewRegistry(WithLoader(func(p string) ([]byte, error) {
		p = filepath.ToSlash(p)
		asked = append(asked, p)
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, ModuleFileDoesNotExistError
	}))
	rr, err := r.Enable(vm)
	if err != nil {
		t.Fatal(err)
	}
	_, err = rr.Require("./dir/m")
	var ex *js.Exception
	if !errors.As(err, &ex) {
		t.Fatalf("got %v, want the module's throw", err)
	}
	return ex.Stack(), asked
}

// With source maps enabled, a module's stack frames are mapped through the source map its
// sourceMappingURL names: a file next to the module, read through the Registry's loader, or an inline
// data: URL. The map's sources resolve against the module's path. The module's own code is a function
// called on module.exports, which V8 names "Object.<anonymous>".
func TestSourceMapStackFrames(t *testing.T) {
	want := "Error: boom\n    at f (dir/m.ts:10:5)\n    at Object.<anonymous> (dir/m.ts:20:1)"
	for _, native := range []bool{false, true} {
		stack, asked := requireStack(t, map[string]string{
			"dir/m.js":     smModule + "//# sourceMappingURL=m.js.map",
			"dir/m.js.map": smJSON(),
		}, native, true)
		if !strings.HasPrefix(stack, want) {
			t.Errorf("native=%v file map: got %q, want prefix %q", native, stack, want)
		}
		if !strings.Contains(strings.Join(asked, ","), "dir/m.js.map") {
			t.Errorf("native=%v: the map was not read through the loader (asked %v)", native, asked)
		}
		stack, _ = requireStack(t, map[string]string{
			"dir/m.js": smModule + "//# sourceMappingURL=data:application/json;charset=utf-8;base64," +
				base64.StdEncoding.EncodeToString([]byte(smJSON())),
		}, native, true)
		if !strings.HasPrefix(stack, want) {
			t.Errorf("native=%v inline map: got %q, want prefix %q", native, stack, want)
		}
	}
}

// Without a source map a module's frames are its own positions: the CommonJS wrapper the loader puts
// in front of line 1 does not shift the columns, and a map that cannot be loaded is ignored.
func TestModuleFramesWithoutSourceMap(t *testing.T) {
	for _, src := range []string{
		`throw new Error("x")`,
		"throw new Error(\"x\")\n//# sourceMappingURL=missing.js.map",
	} {
		stack, _ := requireStack(t, map[string]string{"dir/m.js": src}, false, true)
		if want := "Error: x\n    at Object.<anonymous> (" + filepath.FromSlash("dir/m.js") + ":1:7)"; !strings.HasPrefix(stack, want) {
			t.Errorf("%q: got %q, want prefix %q", src, stack, want)
		}
	}
}

// A user's Error.prepareStackTrace still formats the stack once a mapped module has installed the
// source-map formatting, called with the error and V8's call sites, the positions unmapped.
func TestSourceMapUserPrepareStackTrace(t *testing.T) {
	stack, _ := requireStack(t, map[string]string{
		"dir/m.js": "Error.prepareStackTrace = function (e, s) { return [this === Error, e.message, s[0].getLineNumber()].join(); };\n" +
			"throw new Error(\"u\");\n//# sourceMappingURL=m.js.map",
		"dir/m.js.map": smJSON(),
	}, false, true)
	if stack != "true,u,2" {
		t.Errorf("got %q", stack)
	}
}

// Source maps are off by default, as in node: the frames stay the module's own, and the map is not
// even read.
func TestSourceMapsOffByDefault(t *testing.T) {
	stack, asked := requireStack(t, map[string]string{
		"dir/m.js":     smModule + "//# sourceMappingURL=m.js.map",
		"dir/m.js.map": smJSON(),
	}, false, false)
	if want := "Error: boom\n    at f (" + filepath.FromSlash("dir/m.js") + ":"; !strings.HasPrefix(stack, want) {
		t.Errorf("got %q, want prefix %q", stack, want)
	}
	if strings.Contains(strings.Join(asked, ","), "dir/m.js.map") {
		t.Errorf("the map was read with source maps off (asked %v)", asked)
	}
}
