//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestCoreObjectLookups: __lookupGetter__ and __lookupSetter__ answer in machine code over ordinary
// objects, through a chain, past a property hash index and its deleted entries, and what they leave to
// Go (a Proxy, a function or an array on the chain) answers as Go does; so does Error.isError.
func TestCoreObjectLookups(t *testing.T) {
	runCoreCases(t, []coreCase{
		{`var o = {get a() { return 1 }, set b(v) {}, c: 1}; [typeof o.__lookupGetter__('a'), o.__lookupGetter__('b'), o.__lookupSetter__('b') !== undefined, o.__lookupGetter__('c'), o.__lookupGetter__('d'), typeof o.__lookupGetter__(['', 'a'].join('')), o.__lookupGetter__(['q', 'q'].join(''))].join()`,
			"function,,true,,,function,", coreout.WholeObjectPrototypeLookupGetter, false},
		{`var p = Object.create(Object.create({set x(v) {}, y: 2})); [p.__lookupSetter__('x') !== undefined, p.__lookupSetter__('y'), p.__lookupGetter__('x'), p.__lookupSetter__('__proto__') !== undefined].join()`,
			"true,,,true", coreout.WholeObjectPrototypeLookupSetter, false},
		{`var big = Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i])); delete big.k3; Object.defineProperty(big, 'k3', {get() { return 3 }}); Object.defineProperty(big, 'k39', {set(v) {}});
			[big.__lookupGetter__('k3') !== undefined, big.__lookupGetter__('k5'), big.__lookupSetter__('k39') !== undefined, big.__lookupGetter__('zz')].join()`,
			"true,,true,", coreout.WholeObjectPrototypeLookupGetter, false},
		{`var big = Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i])); Object.defineProperty(big, 'k3', {get() { return 3 }, configurable: true}); delete big.k3;
			[big.__lookupGetter__('k3'), big.__lookupGetter__('k4')].join()`, ",", coreout.WholeObjectPrototypeLookupGetter, false},
		{`var o = {a0: 0, a1: 1, a2: 2, a3: 3, a4: 4, a5: 5, a6: 6, a7: 7, a8: 8, get g() { return 1 }, a10: 10, set s(v) {}};
			var m = Object.fromEntries(Array.from({length: 20}, (_, i) => ['k' + i, i])); Object.defineProperty(m, 'k15', {get() { return 15 }});
			var w = {a0: 0, a1: 1, a2: 2, a3: 3, a4: 4, a5: 5, a6: 6, a7: 7, a8: 8, a9: 9}; for (var i = 0; i < 18; i++) w['b' + i] = i; Object.defineProperty(w, 'z', {get() { return 0 }});
			[o.__lookupGetter__('g') !== undefined, o.__lookupSetter__('s') !== undefined, o.__lookupGetter__('a10'), m.__lookupGetter__('k15') !== undefined, m.__lookupGetter__('k2'), w.__lookupGetter__('z') !== undefined].join()`,
			"true,true,,true,,true", coreout.WholeObjectPrototypeLookupGetter, false},
		{`var a = Object.setPrototypeOf([1, 2], {get length() { return 1 }, get 0() { return 2 }, get z() { return 3 }}); [a.__lookupGetter__('length'), a.__lookupGetter__('0'), a.__lookupGetter__('z') !== undefined].join()`,
			",,true", coreout.WholeObjectPrototypeLookupGetter, true},
		{`var e = new Error('x'); var big = Object.assign(new TypeError('t'), Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i])));
			[Error.isError(e), Error.isError(big), Error.isError({}), Error.isError(Object.create(Error.prototype)), Error.isError(5), Error.isError()].join()`,
			"true,true,false,false,false,false", 0, false},
		{`[Error.isError(new Proxy(new Error('p'), {})), Error.isError(Object.assign(function () {}, {})), Error.isError(Object.setPrototypeOf(new Error('s'), null))].join()`, "false,false,true", 0, false},
		{`var f = function () {}; Object.defineProperty(f, 'g', {get() { return 1 }}); [typeof f.__lookupGetter__('g'), new Proxy({get q() { return 1 }}, {}).__lookupGetter__('q') !== undefined].join()`,
			"function,true", coreout.WholeObjectPrototypeLookupGetter, true},
		{`var o = Object.create(Object.create({a: 1, get g() { return 2 }})); o.b = 3; var big = Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i])); delete big.k3; big.k3 = 33;
			var gone = Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i])); delete gone.k5; delete gone.k6;
			[Reflect.has(o, 'a'), Reflect.has(o, 'g'), Reflect.has(o, 'zz'), Reflect.has(Object.create(big), 'k3'), Reflect.has(big, 'k99'), Reflect.has(gone, 'k5'), Reflect.has(gone, 'k7')].join()`,
			"true,true,false,true,false,false,true", coreout.WholeReflectHas, false},
		{`var big = Object.fromEntries(Array.from({length: 120}, (_, i) => ['k' + i, i])); var keys = Array.from({length: 120}, (_, i) => 'k' + i);
			[keys.every(k => Reflect.has(big, k)), keys.map(k => Reflect.get(big, k)).join() === keys.map((_, i) => i).join(), keys.some(k => Reflect.has(big, k + 'x'))].join()`,
			"true,true,false", coreout.WholeReflectHas, false},
		{`var e = new Error('x'); Object.setPrototypeOf(e, {get '\0ErrorData'() { return 1 }});
			[typeof e.__lookupGetter__('\0ErrorData'), Error.isError({'\0ErrorData': 1}), Error.isError(Object.assign(new Error('y'), {'\0ErrorData': 2}))].join()`,
			"function,false,true", coreout.WholeObjectPrototypeLookupGetter, false},
		{`var o = Object.create(Object.create({a: 1, get g() { return 2 }})); o.b = 3; var big = Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i])); delete big.k3; big.k3 = 33;
			[Reflect.get(o, 'a'), Reflect.get(o, 'b'), Reflect.get(o, 'zz'), Reflect.get(Object.create(big), 'k3'), Reflect.get(big, 'k39')].join()`,
			"1,3,,33,39", coreout.WholeReflectGet, false},
		{`[Reflect.get({get g() { return 2 }}, 'g'), Reflect.get([7], '0'), Reflect.get(globalThis, 'Math') === Math].join()`, "2,7,true", coreout.WholeReflectGet, true},
		{`var g = Object.getOwnPropertyDescriptor(Object.prototype, '__proto__').get; [g.call({}) === Object.prototype, g.call(Object.create(null)), g.call(function () {}) === Function.prototype, g.call([]) === Array.prototype].join()`,
			"true,,true,true", coreout.WholeObjectPrototypeGetProto, false},
		{`function F() {} var f = new F(); class A extends F {} var a = new A(); var h = Function.prototype[Symbol.hasInstance];
			[h.call(F, f), h.call(F, a), h.call(A, f), h.call(F, {}), h.call(F, 5), h.call({}, f), h.call(Array, []), h.call(Object, F)].join()`,
			"true,true,false,false,false,false,true,true", coreout.WholeFunctionPrototypeHasInstance, false},
		{`function F() {} var h = Function.prototype[Symbol.hasInstance]; [h.call(F.bind(null), new F()), h.call(F, new Proxy({}, {})), h.call(new Proxy(F, {}), new F()), h.call(Object.assign(F.bind(null), {prototype: {}}), new F())].join()`,
			"true,false,true,true", coreout.WholeFunctionPrototypeHasInstance, true},
		{`var t = 0; try { Object.getOwnPropertyDescriptor(Function.prototype, 'caller').set.call(1) } catch (e) { t = e instanceof TypeError } t`, "true", 0, false},
	})
}

// coreCase is a script, the string its completion value gives, and whether the kernel of whole id
// whole left any call to Go (with whole 0, not checked).
type coreCase struct {
	src, want string
	whole     uint64
	left      bool
}

func runCoreCases(t *testing.T, cases []coreCase) {
	t.Helper()
	for i, c := range cases {
		v := New(mem.New(1<<24, 1<<18), WithHandoffCensus())
		if err := v.LoadProgram(compileProgram(t, c.src)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if s := v.ToString(got); s != c.want {
			t.Errorf("case %d: got %q, want %q", i, s, c.want)
		}
		if c.whole == 0 {
			continue
		}
		if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", c.whole)]; (n > 0) != c.left {
			t.Errorf("case %d: %d calls left to Go, want any: %v", i, n, c.left)
		}
	}
}

// TestCoreReflectDeferredNamespace: Reflect.has and Reflect.get of an export on a deferred namespace,
// or on an object it is the prototype of, evaluate the module first, as [[HasProperty]] and [[Get]]
// do.
func TestCoreReflectDeferredNamespace(t *testing.T) {
	for _, src := range []string{"Reflect.has(ns, 'x')", "Reflect.get(ns, 'x')", "Reflect.has(Object.create(ns), 'x')", "Reflect.get(Object.create(ns), 'x')"} {
		art := compileModuleArt(t, `$evaluated(); export const x = 41;`)
		evaluations := 0
		v := loadVM(t, mem.New(1<<20, 1<<16), `import.defer('mod').then(function (ns) { $log(String(`+src+`) + ' evals=' + $evals()) })`)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) { return art, spec, nil })
		var log []string
		defineHost(t, v, "$log", func(args []value.Value) value.Value {
			log = append(log, v.toString(arg(args, 0)))
			return value.Undefined
		})
		defineHost(t, v, "$evaluated", func(_ []value.Value) value.Value {
			evaluations++
			return value.Undefined
		})
		defineHost(t, v, "$evals", func(_ []value.Value) value.Value { return value.Number(float64(evaluations)) })
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		want := "true evals=1"
		if strings.Contains(src, "get") {
			want = "41 evals=1"
		}
		if len(log) != 1 || log[0] != want {
			t.Errorf("%s: got %q, want %q", src, log, want)
		}
	}
}

// TestCorePrivateSymbolLookups: by a private symbol, Reflect.has, Reflect.get and __lookupGetter__ see
// an object's own element and an accessor defined by it, and __lookupGetter__ steps over the element
// to its prototype's accessor, as the Go builtins do.
func TestCorePrivateSymbolLookups(t *testing.T) {
	vm := New(mem.New(64<<20, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	sym, err := vm.NewPrivateSymbol("p")
	if err != nil {
		t.Fatal(err)
	}
	o, err := vm.EvalScript("({a: 1})")
	if err != nil {
		t.Fatal(err)
	}
	if err := vm.privateSymPut(o, sym, value.Number(42)); err != nil {
		t.Fatal(err)
	}
	fn, err := vm.EvalScript(`(function (o, s) {
		var p = Object.defineProperty({}, s, {get() { return 1 }, configurable: true});
		return [Reflect.has(o, s), Reflect.get(o, s), o.__lookupGetter__(s), typeof Object.create(p).__lookupGetter__(s), typeof p.__lookupGetter__(s), typeof Object.setPrototypeOf(o, p).__lookupGetter__(s)].join();
	})`)
	if err != nil {
		t.Fatal(err)
	}
	want, err := vm.Call(fn, value.Undefined, []value.Value{o, sym})
	if err != nil {
		t.Fatal(err)
	}
	if got := vm.toString(want); got != "true,42,,undefined,function,undefined" {
		t.Errorf("got %q", got)
	}
}
