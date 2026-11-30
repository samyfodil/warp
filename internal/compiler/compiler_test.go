package compiler

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/parser"
)

// compileSrc parses src and compiles it, failing the test on any error.
func compileSrc(t *testing.T, src string) *bytecode.Artifact {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse(%q): %v", src, err)
	}
	art, err := Compile(prog)
	if err != nil {
		t.Fatalf("compile(%q): %v", src, err)
	}
	return art
}

// wantConsts asserts the constant pool holds exactly the given numbers, in order.
func wantConsts(t *testing.T, art *bytecode.Artifact, want ...float64) {
	t.Helper()
	if len(art.Constants) != len(want) {
		t.Fatalf("constants = %v, want %v", art.Constants, want)
	}
	for i, w := range want {
		v := art.Constants[i]
		if !v.IsNumber() || v.Number() != w {
			t.Fatalf("constant %d = %v, want %v", i, v, w)
		}
	}
}

func TestCompileGolden(t *testing.T) {
	cases := []struct {
		name   string
		src    string
		want   string
		consts []float64
	}{
		{
			name: "number",
			src:  "1",
			want: "func <main>/0 (regs=1):\n" +
				"  0000  LOADSMALLINT r0, #1\n" +
				"  0001  RETURN      r0\n",
			consts: []float64{},
		},
		{
			name: "unary minus folds",
			src:  "-5",
			want: "func <main>/0 (regs=1):\n" +
				"  0000  LOADSMALLINT r0, #-5\n" +
				"  0001  RETURN      r0\n",
			consts: []float64{},
		},
		{
			name: "constant arithmetic folds",
			src:  "1 + 2 * 3",
			want: "func <main>/0 (regs=1):\n" +
				"  0000  LOADSMALLINT r0, #7\n" +
				"  0001  RETURN      r0\n",
			consts: []float64{},
		},
		{
			name: "sub and div fold",
			src:  "10 - 4 / 2",
			want: "func <main>/0 (regs=1):\n" +
				"  0000  LOADSMALLINT r0, #8\n" +
				"  0001  RETURN      r0\n",
			consts: []float64{},
		},
		{
			name: "modulo folds",
			src:  "7 % 3",
			want: "func <main>/0 (regs=1):\n" +
				"  0000  LOADSMALLINT r0, #1\n" +
				"  0001  RETURN      r0\n",
			consts: []float64{},
		},
		{
			name: "constant folds whole",
			src:  "2 % 2 + (2 % 2)",
			want: "func <main>/0 (regs=1):\n" +
				"  0000  LOADSMALLINT r0, #0\n" +
				"  0001  RETURN      r0\n",
			consts: []float64{},
		},
		{
			name: "multi-statement keeps last, discards earlier temps",
			src:  "1; 2 + 3",
			want: "func <main>/0 (regs=1):\n" +
				"  0000  LOADSMALLINT r0, #1\n" +
				"  0001  LOADSMALLINT r0, #5\n" +
				"  0002  RETURN      r0\n",
			consts: []float64{},
		},
		{
			name: "empty program returns undefined",
			src:  "",
			want: "func <main>/0 (regs=1):\n" +
				"  0000  LOADUNDEF   r0\n" +
				"  0001  RETURN      r0\n",
			consts: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			art := compileSrc(t, tc.src)
			if got := bytecode.Disassemble(art); got != tc.want {
				t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, tc.want)
			}
			wantConsts(t, art, tc.consts...)
		})
	}
}

func TestCompileStrings(t *testing.T) {
	// A string literal interns into the Strings pool and loads a StringConst placeholder. A `+`
	// chain of pure string literals folds at compile time (foldStringConcat) into one interned string.
	art := compileSrc(t, `"foo" + "bar"`)

	want := "func <main>/0 (regs=1):\n" +
		"  0000  LOADCONST   r0, k0  ; \"foobar\"\n" +
		"  0001  RETURN      r0\n"
	if got := bytecode.Disassemble(art); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	if len(art.Strings) != 1 || art.Strings[0] != "foobar" {
		t.Fatalf("Strings = %q, want [foobar]", art.Strings)
	}
	for i, k := range art.Constants {
		if !k.IsStringConst() {
			t.Fatalf("constant %d = %v, want a StringConst", i, k)
		}
	}
}

// Identical string literals dedup to one pool entry and one constant.
func TestCompileStringDedup(t *testing.T) {
	art := compileSrc(t, `"x" + "x"`)
	if len(art.Strings) != 1 {
		t.Fatalf("Strings = %q, want one entry", art.Strings)
	}
	if len(art.Constants) != 1 {
		t.Fatalf("Constants = %v, want one entry", art.Constants)
	}
}

func TestCompileOperators(t *testing.T) {
	srcs := []string{
		"1 < 2", "1 <= 2", "1 > 2", "1 >= 2", "1 == 2", "1 != 2", "1 === 2", "1 !== 2",
		"1 & 2", "1 | 2", "1 ^ 2", "1 << 2", "1 >> 2", "1 >>> 2", "~1",
		"2 ** 3", "!1", "+1", "void 1", "typeof 1",
		"true", "false", "null",
	}
	for _, src := range srcs {
		t.Run(src, func(t *testing.T) {
			prog, err := parser.Parse("test.js", src)
			if err != nil {
				t.Fatalf("parse(%q): %v", src, err)
			}
			if _, err := Compile(prog); err != nil {
				t.Fatalf("compile(%q): %v", src, err)
			}
		})
	}
}

// A break/continue across a finally compiles in every frame kind, generators and async included.
// Results are covered in internal/js/runtime (finallyScopeCases); this only asserts the compiler accepts them.
func TestCompileBreakAcrossFinally(t *testing.T) {
	for name, src := range map[string]string{
		"generator":            "function* g() { for (;;) { try { break; } finally {} } }",
		"generator method":     "class C { *m() { for (;;) { try { break; } finally {} } } }",
		"generator yield":      "function* g() { for (;;) { try { break; } finally { yield 1 } } }",
		"generator continue":   "function* g() { for (var i=0;i<2;i++) { try { continue } finally { yield 1 } } }",
		"async":                "async function a() { for (;;) { try { break; } finally { await 0 } } }",
		"async generator":      "async function* a() { for (;;) { try { break; } finally { await 0; yield 1 } } }",
		"async labeled break":  "async function a() { L: for(;;){ for(;;){ try { break L } finally { await 0 } } } }",
		"plain function":       "function f() { for (;;) { try { break; } finally {} } }",
		"nested two finallys":  "function* g() { for (;;) { try { try { break } finally { yield 1 } } finally { yield 2 } } }",
		"top-level await main": "for (;;) { try { break } finally { await 0 } }",
	} {
		t.Run(name, func(t *testing.T) {
			isModule := strings.Contains(name, "top-level")
			var prog *ast.Program
			var err error
			if isModule {
				prog, err = parser.ParseModule("test.js", src)
			} else {
				prog, err = parser.Parse("test.js", src)
			}
			if err != nil {
				t.Fatalf("parse(%q): unexpected parse error: %v", src, err)
			}
			if isModule {
				_, err = CompileModule(prog)
			} else {
				_, err = Compile(prog)
			}
			if err != nil {
				t.Fatalf("compile(%q): %v", src, err)
			}
		})
	}
}

func TestUnreachableTailIsCleared(t *testing.T) {
	dis := bytecode.Disassemble(compileSrc(t, `function f(o){ if (o) { return 1 } else { return 2 } }`))
	_, body, ok := strings.Cut(dis, "func f/")
	if !ok {
		t.Fatalf("no f in\n%s", dis)
	}
	if strings.Contains(body, "LOADUNDEF") {
		t.Errorf("implicit return after both arms returned was kept:\n%s", body)
	}
}
