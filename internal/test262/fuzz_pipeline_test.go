package test262

import (
	"strings"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// FuzzPipeline drives arbitrary source through the whole engine (parse, compile, lower, run on both
// the bytecode and native tiers) and asserts the only outcomes are "it worked" or "it returned an
// error". Layers below the parser have no recover and assert invariants; in a host that runs untrusted
// JS an assertion that fires takes the process down, so they must be unreachable.
//
// Two failure modes are checked:
//
//  1. A panic that escapes. Go's fuzzer treats that as a crash, so no assertion is needed here.
//  2. A panic the parser recovered. parser.Parse turns every panic into
//     "parser: recovered panic: ...", which is never a legitimate way to report a syntax error: the
//     input either is or is not valid JS.
//
// Run:
//
//	scripts/cap -- go test ./internal/test262/ -run FuzzPipeline -count 1        # seeds only
//	scripts/cap -- go test ./internal/test262/ -fuzz FuzzPipeline -fuzztime 10m
//
// The arena is small and the deadline short so a memory-filling or non-terminating input is bounded.
func FuzzPipeline(f *testing.F) {
	for _, s := range fuzzPipelineSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		// Enormous inputs only slow the mutator down; the bugs of interest are structural.
		if len(src) > 8<<10 {
			t.Skip()
		}
		prog, perr := parser.Parse("fuzz.js", src)
		if perr != nil {
			if strings.Contains(perr.Error(), "recovered panic") {
				t.Fatalf("parser panicked (recovered, so this reports as a SyntaxError on possibly "+
					"VALID source): %v\nsource: %q", perr, src)
			}
			return // an ordinary syntax error is the expected outcome for most mutations
		}
		art, cerr := compiler.Compile(prog)
		if cerr != nil {
			return // a compile bailout is a legitimate refusal
		}
		for _, native := range []bool{false, true} {
			runFuzzTier(art, native)
		}
	})
}

// runFuzzTier loads and runs one program on one tier. Any error is fine — a JS throw, an
// arena OOM, a stack-limit refusal, a deadline. Only a panic (which propagates out to the fuzzer) or
// a hang is a finding. The native tier is included deliberately: it is the only path that reaches
// codegen, and a native-only assertion would otherwise never be exercised.
func runFuzzTier(art *bytecode.Artifact, native bool) {
	var opts []jsruntime.Option
	if native {
		opts = append(opts, jsruntime.WithNative())
	}
	v := jsruntime.New(mem.New(8<<20, 128<<10), opts...)
	defer v.Close()
	if err := v.LoadProgram(art); err != nil {
		return
	}
	if err := installHarness(v); err != nil {
		return
	}
	v.SetDeadline(time.Now().Add(250 * time.Millisecond))
	v.Run()
}

// Seeds. Byte mutation alone almost never produces valid JS, so these give the mutator a foothold on
// the shapes that reach the unprotected layers: closures and classes (lowering), loops (LICM and the
// int spines), regexp literals, and property/string growth (the arena paths). Some are regression seeds.
var fuzzPipelineSeeds = []string{
	// --- historical bugs, kept so a mutation near them is cheap to reach ---
	`var s = "a\u{10FFFF}b"; s.length`,
	`/b{9007199254740991}/.test("")`,
	`/(z)((a+)?(b+)?(c))*/.exec("zaacbbbcac")`,
	`var o={x:1}; with(o){ var {x} = {x:42} } x`,
	`Number("\u{FEFF}1") + Number("\u{85}1")`,
	`var o={}; for(var i=0;i<40;i++){ o["k"+i]=i } Object.keys(o).length`,
	// --- lowering / LICM / int spines ---
	`var s=0; for(var i=0;i<100;i++){ s+=i*2 } s`,
	`function f(n){ return n<2?n:f(n-1)+f(n-2) } f(12)`,
	`var a=[1,2,3]; a.map(x=>x*2).filter(x=>x>2).reduce((p,c)=>p+c,0)`,
	`(function(){ var x=1; return function(){ return ++x } })()()`,
	`for (let i=0;i<3;i++) { setTimeout } label: for(;;){ break label }`,
	// --- classes, private names, accessors ---
	`class A { #x=1; get x(){return this.#x} set x(v){this.#x=v} static s=2 } new A().x`,
	`class B extends Array { constructor(){ super(); this.k=1 } } new B().k`,
	// --- generators, async, iterators ---
	`function* g(){ yield 1; yield* [2,3] } [...g()]`,
	`async function h(){ return await 1 } h()`,
	`var it={[Symbol.iterator](){return {next(){return {done:true}}}}}; [...it]`,
	// --- destructuring, spread, rest ---
	`var {a=1,...r} = {b:2,c:3}; var [x,,y=4] = [1,2]; [a,x,y]`,
	`function f(...r){ return r.length } f(1,2,3)`,
	// --- try/finally, completion values, with, eval ---
	`var v = eval('99; do { try { 39 } finally { 42; break } } while(false)'); v`,
	`try { null.x } catch(e) { e instanceof TypeError } finally { 1 }`,
	// --- regexp surface (the regexp engine's assertions) ---
	`/(?<n>a)|(?<n>b)/u.exec("b")`,
	`"abc".replace(/(?:(?=(abc)))?a/, "$1")`,
	`new RegExp("\\p{Script=Han}", "v").test("X")`,
	`/a{2,3}?/.exec("aaaa")`,
	// --- proxies, getters, exotic objects ---
	`new Proxy({}, {get(){return 1}}).anything`,
	`Object.defineProperty({}, "p", {get(){return 1}}).p`,
	// --- typed arrays and the arena ---
	`new Uint8Array(new ArrayBuffer(8).transferToImmutable()).length`,
	`var b=new ArrayBuffer(8,{maxByteLength:16}); b.resize(16); b.byteLength`,
	// --- deep nesting / long chains, for the assertion-heavy passes ---
	`((((((((((1))))))))))`,
	`var x = 1 + 2 * 3 - 4 / 5 % 6 ** 7 & 8 | 9 ^ 10 << 11 >> 12 >>> 13; x`,
	`a?.b?.[c]?.(d) ?? e`,
}
