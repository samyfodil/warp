package warpfile_test

import (
	"reflect"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/warpfile"
)

func roundTripArtifacts(t *testing.T) map[string]*bytecode.Artifact {
	t.Helper()
	scripts := map[string]string{
		"globals":     `var a = 1; let b = 2; const c = 3; function f(x, ...r) { return arguments.length + x } class K { #p = 1; static s = 2; get g() { return this.#p } } a + b + c + f(1)`,
		"templates":   "var n = 1; function tag(s, ...v) { return s.raw.join('|') + v.join() } tag`a${n}\\u{zz}b${n + 1}c` + `x${n}y${n}z`",
		"typed":       `var t = new Uint8Array(8); var d = new DataView(new ArrayBuffer(4)); t[1] = 5; d.setInt8(0, 1); t[1] + 10n`,
		"classes":     `class A { constructor() { this.x = 1 } m() { return super.toString } } class B extends A { f = 2; constructor() { super() } static { B.z = 1 } } new B()`,
		"generators":  `function* g() { yield 1; yield* [2] } async function h() { await 1; for await (const x of []) {} } for (const v of g()) {} h()`,
		"destructure": `const { a, b: [c = 2, ...d], ...e } = { a: 1, b: [1] }; label: for (let i = 0; i < 3; i++) { try { if (i) break label } catch { } finally { } }`,
		"empty":       ``,
	}
	arts := map[string]*bytecode.Artifact{}
	for name, src := range scripts {
		p, err := parser.Parse(name+".js", src)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		a, err := compiler.Compile(p)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		arts[name] = a
	}
	mod := `import d, { x as y } from "m"; import * as ns from "n"; export { y as z }; export * from "o"; export * as q from "p"; export default function () {} export const k = 1; export { r } from "s"`
	p, err := parser.ParseModule("m.mjs", mod)
	if err != nil {
		t.Fatal(err)
	}
	if arts["module"], err = compiler.CompileModule(p); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"eval":      `var ev = 1; function ef() {} { function bf() {} } ev`,
		"envevalfn": `function outer() { var q = 1; return function () { return eval("var w = q; w") } }`,
	} {
		p, err := parser.ParseEval(name+".js", src, false)
		if err != nil {
			t.Fatal(err)
		}
		if arts[name], err = compiler.CompileEvalEnv(p, false, false, false, false, false, nil); err != nil {
			t.Fatal(err)
		}
	}
	p, err = parser.Parse("env.js", `function outer() { var q = 1; return eval("q") }`)
	if err != nil {
		t.Fatal(err)
	}
	if arts["envshapes"], err = compiler.Compile(p); err != nil {
		t.Fatal(err)
	}
	return arts
}

// TestArtifactRoundTrip compares every field with reflect.DeepEqual, so a field added to
// bytecode.Artifact or FuncProto that the codec drops fails here.
func TestArtifactRoundTrip(t *testing.T) {
	var sawEnv, sawModule, sawTemplate, sawGlobals bool
	for name, a := range roundTripArtifacts(t) {
		blob, err := warpfile.EncodeCode(a)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := warpfile.DecodeCode(blob)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !reflect.DeepEqual(a, got) {
			t.Fatalf("%s: round trip differs\nwant %+v\n got %+v", name, a, got)
		}
		sawEnv = sawEnv || len(a.EnvShapes) > 0
		sawModule = sawModule || a.ModuleRecord != nil
		sawTemplate = sawTemplate || len(a.Templates) > 0 && len(a.Concats) > 0
		sawGlobals = sawGlobals || len(a.GlobalVars) > 0 && len(a.GlobalLexicals) > 0 && len(a.GlobalFuncs) > 0
	}
	if !sawEnv || !sawModule || !sawTemplate || !sawGlobals {
		t.Fatalf("corpus does not exercise every table: env %v module %v template %v globals %v", sawEnv, sawModule, sawTemplate, sawGlobals)
	}
}

// TestCodecMatchesTypeWalk: on compiled programs, the generated codec writes and reads exactly what the
// walk over the stored types does (warpfile.CheckCodec).
func TestCodecMatchesTypeWalk(t *testing.T) {
	for name, a := range roundTripArtifacts(t) {
		if err := warpfile.CheckCodec(a); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestDecodeHardened flips every byte and truncates at every length: decoding returns an error or an
// artifact, never panics.
func TestDecodeHardened(t *testing.T) {
	a := roundTripArtifacts(t)["globals"]
	blob, err := warpfile.EncodeCode(a)
	if err != nil {
		t.Fatal(err)
	}
	for i := range blob {
		bad := append([]byte(nil), blob...)
		bad[i] ^= 0x5a
		if _, err := warpfile.DecodeCode(bad); err == nil {
			t.Fatalf("flip at %d decoded cleanly", i)
		}
		if _, err := warpfile.DecodeCode(blob[:i]); err == nil {
			t.Fatalf("truncation to %d decoded cleanly", i)
		}
	}
}
