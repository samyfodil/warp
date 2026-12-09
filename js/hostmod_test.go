package js

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostmod"
)

//go:embed testdata/hostmod_all.wit
var hostmodAllWIT string

const allIface = "acme:all/types@1.0.0"

// blobHost implements acme:all/types' blob resource, counting drops per rep.
type blobHost struct {
	blobs   map[uint32][]byte
	next    uint32
	dropped map[uint32]int
}

func (bh *blobHost) mint(data []byte) uint32 {
	bh.next++
	bh.blobs[bh.next] = data
	return bh.next
}

func allRegistry(t testing.TB) (*hostmod.Registry, *blobHost) {
	t.Helper()
	reg := hostmod.New()
	if err := reg.DefineSource("hostmod_all.wit", hostmodAllWIT); err != nil {
		t.Fatal(err)
	}
	bh := &blobHost{blobs: map[uint32][]byte{}, dropped: map[uint32]int{}}
	echo := func(_ context.Context, args []hostmod.Value) ([]hostmod.Value, error) { return args[:1], nil }
	ret := func(v hostmod.Value) []hostmod.Value { return []hostmod.Value{v} }
	blob := func(rep hostmod.Value) ([]byte, error) {
		b, ok := bh.blobs[rep.(uint32)]
		if !ok {
			return nil, fmt.Errorf("no blob %d", rep)
		}
		return b, nil
	}
	impls := map[string]hostmod.Func{
		"divide": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			if a[1].(uint32) == 0 {
				return ret(hostmod.ResultValue{IsErr: true, Payload: "division by zero"}), nil
			}
			return ret(hostmod.ResultValue{Payload: a[0].(uint32) / a[1].(uint32)}), nil
		},
		"check": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return ret(hostmod.ResultValue{IsErr: !a[0].(bool)}), nil
		},
		"check-err": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			if a[0].(bool) {
				return ret(hostmod.ResultValue{}), nil
			}
			return ret(hostmod.ResultValue{IsErr: true, Payload: uint32(1)}), nil
		},
		"check-ok": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			if a[0].(bool) {
				return ret(hostmod.ResultValue{Payload: "fine"}), nil
			}
			return ret(hostmod.ResultValue{IsErr: true}), nil
		},
		"fail": func(context.Context, []hostmod.Value) ([]hostmod.Value, error) {
			return nil, errors.New("host failure")
		},
		"[constructor]blob": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return ret(bh.mint(a[0].([]byte))), nil
		},
		"[method]blob.size": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			b, err := blob(a[0])
			return ret(uint32(len(b))), err
		},
		"[method]blob.append": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			b, err := blob(a[0])
			bh.blobs[a[0].(uint32)] = append(b, a[1].([]byte)...)
			return nil, err
		},
		"[static]blob.merge": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			x, err := blob(a[0])
			if err != nil {
				return nil, err
			}
			y, err := blob(a[1])
			if err != nil {
				return nil, err
			}
			delete(bh.blobs, a[1].(uint32)) // own: the host disposes of it
			return ret(bh.mint(append(append([]byte(nil), x...), y...))), nil
		},
		"blob-size": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			b, err := blob(a[0])
			return ret(uint32(len(b))), err
		},
		"consume": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			b, err := blob(a[0])
			delete(bh.blobs, a[0].(uint32))
			return ret(uint32(len(b))), err
		},
		"latest": func(context.Context, []hostmod.Value) ([]hostmod.Value, error) {
			return ret(bh.next), nil
		},
	}
	for _, name := range []string{"echo-bool", "echo-s8", "echo-u8", "echo-s16", "echo-u16", "echo-s32", "echo-u32",
		"echo-s64", "echo-u64", "echo-f32", "echo-f64", "echo-char", "echo-string", "echo-point", "echo-person",
		"echo-shape", "echo-color", "echo-perms", "echo-opt", "echo-opt-opt", "echo-bytes", "echo-u32s",
		"echo-strings", "echo-points", "echo-tuple", "echo-res", "echo-opt-res", "echo-map"} {
		impls[name] = echo
	}
	for name, fn := range impls {
		if err := reg.Implement(allIface, name, fn); err != nil {
			t.Fatal(err)
		}
	}
	if err := reg.ImplementResource(allIface, "blob", func(_ context.Context, rep uint32) error {
		bh.dropped[rep]++
		delete(bh.blobs, rep)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return reg, bh
}

// hostmodJS asserts every mapping of docs/58 §3 from JS; fails collects what differs.
const hostmodJS = `import * as t from "acme:all/types@1.0.0";
import { echoU8, Blob } from "acme:all/types";
export const fails = [];
const show = (v) => {
  if (typeof v === "bigint") return v + "n";
  if (typeof v === "string") return JSON.stringify(v);
  if (v instanceof Map) return "Map(" + show([...v]) + ")";
  if (ArrayBuffer.isView(v)) return v.constructor.name + "[" + [...v].map(show).join(",") + "]";
  if (Array.isArray(v)) return "[" + v.map(show).join(",") + "]";
  if (v && typeof v === "object") return "{" + Object.keys(v).map((k) => k + ":" + show(v[k])).join(",") + "}";
  return Object.is(v, -0) ? "-0" : String(v);
};
const eq = (got, want, what) => { if (show(got) !== show(want)) fails.push(what + ": got " + show(got) + ", want " + show(want)); };
const throws = (fn, check, what) => {
  try { fn(); fails.push(what + ": did not throw"); }
  catch (e) { const why = check(e); if (why !== true) fails.push(what + ": threw " + (e && e.constructor && e.constructor.name) + " " + (e && e.message) + (why ? " (" + why + ")" : "")); }
};
const isType = (C, re) => (e) => e instanceof C && (!re || re.test(e.message)) || "want " + C.name;
const cerr = (payload, message, enumerable) => (e) => {
  if (!(e instanceof Error) || e.constructor.name !== "ComponentError") return "want ComponentError";
  if (show(e.payload) !== show(payload)) return "payload " + show(e.payload);
  if (e.message !== message) return "message " + JSON.stringify(e.message);
  if (Object.getOwnPropertyDescriptor(e, "payload").enumerable !== enumerable) return "payload enumerability";
  return true;
};

eq(Object.keys(t).join(","), "Blob,blobSize,check,checkErr,checkOk,consume,divide,echoBool,echoBytes,echoChar,echoColor,echoF32,echoF64,echoMap,echoOpt,echoOptOpt,echoOptRes,echoPerms,echoPerson,echoPoint,echoPoints,echoRes,echoS16,echoS32,echoS64,echoS8,echoShape,echoString,echoStrings,echoTuple,echoU16,echoU32,echoU32s,echoU64,echoU8,fail,latest", "exports");
eq(echoU8 === t.echoU8 && Blob === t.Blob, true, "unversioned alias shares the module's values");

eq(t.echoBool(true), true, "bool"); eq(t.echoBool(0), false, "bool 0"); eq(t.echoBool("x"), true, "bool truthy");
eq(t.echoS8(-5), -5, "s8"); eq(t.echoS8(200), -56, "s8 wraps"); eq(t.echoU8(263), 7, "u8 wraps"); eq(t.echoU8(-1), 255, "u8 -1");
eq(t.echoU8(3.9), 3, "u8 truncates"); eq(t.echoS16(40000), -25536, "s16 wraps"); eq(t.echoU16(-1), 65535, "u16 -1");
eq(t.echoS32(2 ** 31), -(2 ** 31), "s32 wraps"); eq(t.echoU32(-1), 4294967295, "u32 -1"); eq(t.echoU32("12"), 12, "u32 string");
eq(t.echoU32(NaN), 0, "u32 NaN");
throws(() => t.echoU8(1n), isType(TypeError), "u8 of a BigInt");
eq(t.echoS64(-5n), -5n, "s64"); eq(t.echoS64(5), 5n, "s64 of a number"); eq(t.echoS64(2n ** 63n), -(2n ** 63n), "s64 wraps");
eq(t.echoU64(-1n), 2n ** 64n - 1n, "u64 -1"); eq(t.echoU64("7"), 7n, "u64 string");
throws(() => t.echoU64(1.5), isType(RangeError), "u64 of 1.5");
throws(() => t.echoU64(undefined), isType(TypeError), "u64 of undefined");
eq(t.echoF32(1.1), Math.fround(1.1), "f32 rounds"); eq(t.echoF32(-0), -0, "f32 -0"); eq(t.echoF32(-Infinity), -Infinity, "f32 inf");
eq(Number.isNaN(t.echoF32(NaN)), true, "f32 NaN"); eq(t.echoF64(0.1), 0.1, "f64"); eq(t.echoF64("2.5"), 2.5, "f64 string");
throws(() => t.echoF64(1n), isType(TypeError), "f64 of a BigInt");
eq(t.echoChar("x"), "x", "char"); eq(t.echoChar("\u{1F600}"), "\u{1F600}", "astral char");
throws(() => t.echoChar("ab"), isType(TypeError), "two chars");
throws(() => t.echoChar(""), isType(TypeError), "no char");
throws(() => t.echoChar("\uD800"), isType(TypeError), "lone surrogate char");
throws(() => t.echoChar(1), isType(TypeError, /must be a string/), "char of a number");
eq(t.echoString("h\u00e9llo\u{1F600}"), "h\u00e9llo\u{1F600}", "string");
eq(t.echoString("a\uD800b"), "a\uFFFDb", "lone surrogate"); eq(t.echoString("\uDC00\uD800"), "\uFFFD\uFFFD", "reversed pair");
eq(t.echoString("\uD83D" + "\uDE00"), "\u{1F600}", "pair spliced by concatenation");
throws(() => t.echoString(1), isType(TypeError, /expected a string, received \[number\]/), "string of a number");

eq(t.echoPoint({ xCoord: 1, yCoord: -2, extra: 9 }), { xCoord: 1, yCoord: -2 }, "record");
eq(t.echoPoint({}), { xCoord: 0, yCoord: 0 }, "record of missing fields");
throws(() => t.echoPoint(null), isType(TypeError), "record of null");
eq(t.echoPerson({ fullName: "Ada", age: 36, tags: ["a", "b"] }), { fullName: "Ada", age: 36, tags: ["a", "b"] }, "nested record");
eq(t.echoShape({ tag: "circle", val: 2.5 }), { tag: "circle", val: 2.5 }, "variant");
eq(t.echoShape({ tag: "rect", val: { xCoord: 1, yCoord: 2 } }), { tag: "rect", val: { xCoord: 1, yCoord: 2 } }, "variant of a record");
eq("val" in t.echoShape({ tag: "empty" }), false, "payloadless case has no val");
eq(t.echoShape({ tag: "not-found", val: 1 }), { tag: "not-found" }, "kebab case tag");
throws(() => t.echoShape({ tag: "notFound" }), isType(TypeError, /invalid variant tag value/), "unknown tag");
throws(() => t.echoShape(undefined), isType(TypeError), "variant of undefined");
eq(t.echoColor("light-green"), "light-green", "enum");
throws(() => t.echoColor("lightGreen"), isType(TypeError, /is not one of the cases of color/), "unknown enum case");
eq(t.echoPerms({ read: true, execAll: 1 }), { read: true, write: false, execAll: true }, "flags");
eq(t.echoPerms(undefined), { read: false, write: false, execAll: false }, "flags of undefined");
throws(() => t.echoPerms(5), isType(TypeError, /only an object/), "flags of a number");
eq(t.echoOpt(5), 5, "option"); eq(t.echoOpt(undefined), undefined, "none"); eq(t.echoOpt(null), undefined, "none of null");
eq(t.echoOptOpt({ tag: "some", val: "x" }), { tag: "some", val: "x" }, "nested option");
eq(t.echoOptOpt({ tag: "none" }), { tag: "none" }, "nested none");
throws(() => t.echoOptOpt("x"), isType(TypeError, /invalid variant specified for option/), "nested option untagged");

const bytes = new Uint8Array([1, 2, 3]);
const echoed = t.echoBytes(bytes);
eq(echoed, new Uint8Array([1, 2, 3]), "list<u8>"); bytes[0] = 9;
eq(echoed[0] === 1 && echoed !== bytes, true, "list<u8> is a copy");
eq(t.echoBytes([1, 2, 255]), new Uint8Array([1, 2, 255]), "list<u8> of an array");
eq(t.echoBytes(new Uint8Array([4, 5]).buffer), new Uint8Array([4, 5]), "list<u8> of an ArrayBuffer");
eq(t.echoBytes(new Uint8Array([9, 8, 7]).subarray(1)), new Uint8Array([8, 7]), "list<u8> of a view");
throws(() => t.echoBytes([256]), isType(TypeError, /invalid u8 value \[256\]/), "list<u8> element out of range");
eq(t.echoU32s(new Uint32Array([1, 4294967295])), new Uint32Array([1, 4294967295]), "list<u32>");
eq(t.echoU32s([1, 2]), new Uint32Array([1, 2]), "list<u32> of an array");
throws(() => t.echoU32s([-1]), isType(TypeError), "list<u32> of -1");
throws(() => t.echoU32s([1.5]), isType(TypeError), "list<u32> of 1.5");
eq(t.echoStrings(["a", "b"]), ["a", "b"], "list<string>");
eq(t.echoPoints([{ xCoord: 1, yCoord: 2 }]), [{ xCoord: 1, yCoord: 2 }], "list<record>");
eq(t.echoTuple([7, "s", 1.5]), [7, "s", 1.5], "tuple");
eq(t.echoMap(new Map([["a", 1], ["b", 2]])), new Map([["a", 1], ["b", 2]]), "map");
throws(() => t.echoMap({ a: 1 }), isType(TypeError, /expected a Map/), "map of an object");

eq(t.echoRes({ tag: "ok", val: 5 }), 5, "outer result ok");
throws(() => t.echoRes({ tag: "err", val: "bad" }), cerr("bad", "bad", false), "outer result err");
throws(() => t.echoRes({ tag: "x" }), isType(TypeError, /invalid variant specified for result/), "result tag");
eq(t.echoOptRes(undefined), undefined, "option<result> none");
const okv = t.echoOptRes({ tag: "ok" });
eq([okv, "val" in okv], [{ tag: "ok", val: undefined }, true], "nested result<_, E> ok");
eq(t.echoOptRes({ tag: "err", val: "e" }), { tag: "err", val: "e" }, "nested result err");
eq(t.divide(7, 2), 3, "divide");
throws(() => t.divide(1, 0), cerr("division by zero", "division by zero", false), "divide by zero");
eq(t.check(true), undefined, "bare result ok");
throws(() => t.check(false), cerr(undefined, "undefined (see error.payload)", true), "bare result err");
eq(t.checkErr(true), undefined, "result<_, E> ok");
throws(() => t.checkErr(false), cerr("light-green", "light-green", false), "result<_, E> err");
eq(t.checkOk(true), "fine", "result<T> ok");
throws(() => t.checkOk(false), cerr(undefined, "undefined (see error.payload)", true), "result<T> err");
throws(() => t.fail(), (e) => (e instanceof Error && e.constructor.name !== "ComponentError" && /host failure/.test(e.message)) || "want a plain Error", "Go error");

const invalid = isType(TypeError, /Resource error: Not a valid "Blob" resource/);
const b = new t.Blob(new Uint8Array([1, 2]));
eq([b instanceof t.Blob, t.Blob.name, typeof b[Symbol.dispose]], [true, "Blob", "function"], "resource class");
eq(b.size(), 2, "method"); b.append([3]); eq(b.size(), 3, "method with arguments"); eq(t.blobSize(b), 3, "borrow");
eq(t.latest() === b && t.latest() === t.latest(), true, "identity of a live rep");
throws(() => t.Blob([1]), isType(TypeError), "constructor without new");
throws(() => t.blobSize({}), invalid, "borrow of a plain object");
throws(() => t.blobSize(undefined), invalid, "borrow of undefined");
throws(() => b.size.call({}), invalid, "method on a plain object");
const c = new t.Blob([9]);
throws(() => t.Blob.merge({}, c), invalid, "a failed call moves nothing");
eq(c.size(), 1, "own argument kept after a failed call");
const m = t.Blob.merge(b, c);
eq(m.size(), 4, "static"); eq(b.size(), 3, "borrowed argument stays valid");
throws(() => c.size(), invalid, "moved own reused");
eq(t.consume(b), 3, "own"); throws(() => b.size(), invalid, "consumed own reused");
throws(() => t.consume(b), invalid, "consumed own passed again");
export const mrep = m;
m[Symbol.dispose](); m[Symbol.dispose]();
throws(() => m.size(), invalid, "disposed");
{ using u = new t.Blob([1]); eq(u.size(), 1, "using"); }
`

func TestHostModulesJS(t *testing.T) {
	t.Run("bytecode", func(t *testing.T) { testHostModulesJS(t, newRT(t, WithInterpreterOnly())) })
	t.Run("native", func(t *testing.T) { testHostModulesJS(t, newRT(t)) })
}

func testHostModulesJS(t *testing.T, r *Runtime) {
	reg, bh := allRegistry(t)
	if err := r.SetHostModules(reg); err != nil {
		t.Fatal(err)
	}
	r.SetModuleHost(mapHost(t, r, map[string]string{"/main.mjs": hostmodJS}))
	ns, _, err := r.EvaluateModule("", "/main.mjs", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	fails, err := r.Iterate(must(t)(ns.Get("fails")))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fails {
		t.Error(f.String())
	}
	// Disposed twice, dropped once; moved and consumed blobs are the host's, never dropped by the binding.
	drops := 0
	for rep, n := range bh.dropped {
		if n != 1 {
			t.Errorf("rep %d dropped %d times", rep, n)
		}
		drops += n
	}
	if drops != 2 {
		t.Errorf("%d drops, want 2 (the disposed merge result and the using block's blob): %v", drops, bh.dropped)
	}
}

// A wrapper nobody disposes is dropped by finalization, on the runtime's thread, once.
func TestHostModuleResourceFinalized(t *testing.T) {
	r := newRT(t, WithMemoryLimit(16<<20))
	reg, bh := allRegistry(t)
	if err := r.SetHostModules(reg); err != nil {
		t.Fatal(err)
	}
	// A plain script, which runs no job: the WeakRefs it makes must not keep their targets past it.
	exports, err := r.HostModuleExports("acme:all/types")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("Blob", exports["Blob"]); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`var kept = new Blob([1]); for (let i = 0; i < 1999; i++) new Blob([i & 255]);`); err != nil {
		t.Fatal(err)
	}
	const n = 2000
	if len(bh.blobs) != n {
		t.Fatalf("%d blobs, want %d", len(bh.blobs), n)
	}
	r.goGC() // the pins Go dropped are found dead
	for i := 0; i < 3; i++ {
		if _, err := r.RunString(`{ let s = 0; for (let i = 0; i < 200000; i++) s += ({ a: "x" + i }).a.length }`); err != nil {
			t.Fatal(err)
		}
	}
	if left := len(bh.blobs); left > n/2 {
		t.Fatalf("%d of %d blobs survived their wrappers", left, n)
	}
	for rep, c := range bh.dropped {
		if c != 1 {
			t.Errorf("rep %d dropped %d times", rep, c)
		}
	}
	kept := r.tGet(t, "kept")
	size := must(t)(kept.Get("size"))
	if v, err := r.Call(size, kept); err != nil || v.String() != "1" {
		t.Fatalf("the live wrapper lost its blob: %v %v", v, err)
	}
	t.Logf("%d of %d blobs left", len(bh.blobs), n)
}

const lendIface = "acme:lend/lend@1.0.0"

// resHost implements acme:lend's res: live holds the reps minted, not yet dropped or taken. Its async
// functions complete when a test calls their done, in out.
type resHost struct {
	next    uint32
	live    map[uint32]bool
	dropped map[uint32]int
	out     []func([]hostmod.Value, error)
}

func (rh *resHost) mint() uint32 {
	rh.next++
	rh.live[rh.next] = true
	return rh.next
}

func (rh *resHost) alive(rep hostmod.Value) error {
	if !rh.live[rep.(uint32)] {
		return fmt.Errorf("rep %d is gone", rep)
	}
	return nil
}

// lendRT is a Runtime whose globals are acme:lend's exports.
func lendRT(t *testing.T) (*Runtime, *resHost) {
	t.Helper()
	reg := hostmod.New()
	if err := reg.DefineSource("lend.wit", `package acme:lend@1.0.0;
interface lend {
  record arg { x: u32 }
  resource res {
    constructor();
    read: func(a: arg) -> u32;
    wait: async func() -> u32;
  }
  take-two: func(a: res, b: res, c: arg) -> u32;
  make-two: func() -> tuple<res, string, res>;
  open: async func() -> res;
}`); err != nil {
		t.Fatal(err)
	}
	rh := &resHost{live: map[uint32]bool{}, dropped: map[uint32]int{}}
	ret := func(v hostmod.Value) []hostmod.Value { return []hostmod.Value{v} }
	for name, fn := range map[string]hostmod.Func{
		"[constructor]res": func(context.Context, []hostmod.Value) ([]hostmod.Value, error) { return ret(rh.mint()), nil },
		"[method]res.read": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return ret(a[1].([]hostmod.Value)[0]), rh.alive(a[0])
		},
		"take-two": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			err := errors.Join(rh.alive(a[0]), rh.alive(a[1]))
			delete(rh.live, a[0].(uint32))
			delete(rh.live, a[1].(uint32))
			return ret(uint32(2)), err
		},
		"make-two": func(context.Context, []hostmod.Value) ([]hostmod.Value, error) {
			return ret([]hostmod.Value{rh.mint(), 42, rh.mint()}), nil
		},
	} {
		if err := reg.Implement(lendIface, name, fn); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"[method]res.wait", "open"} {
		if err := reg.ImplementAsync(lendIface, name, func(_ context.Context, _ []hostmod.Value, done func([]hostmod.Value, error)) {
			rh.out = append(rh.out, done)
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := reg.ImplementResource(lendIface, "res", func(ctx context.Context, rep uint32) error {
		if ctx.Err() != nil {
			t.Errorf("rep %d dropped with a cancelled context", rep)
		}
		rh.dropped[rep]++
		delete(rh.live, rep)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r := newRT(t, WithHostModules(reg))
	ex, err := r.HostModuleExports(lendIface)
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range ex {
		if err := r.Set(name, v); err != nil {
			t.Fatal(err)
		}
	}
	return r, rh
}

// A method's this, borrowed, cannot be disposed by the getter converting its argument runs, and can
// once the call returned.
func TestHostModuleBorrowLentToCall(t *testing.T) {
	r, rh := lendRT(t)
	got := must(t)(r.RunString(`const r = new Res();
let threw;
const n = r.read({ get x() { try { r[Symbol.dispose](); } catch (e) { threw = e.constructor.name + ": " + e.message; } return 5; } });
r[Symbol.dispose]();
[n, threw].join("|")`)).String()
	if got != "5|TypeError: Resource error: Res is lent to a pending call" {
		t.Fatalf("got %q", got)
	}
	if rh.dropped[1] != 1 {
		t.Fatalf("drops %v, want rep 1 once", rh.dropped)
	}
}

// A getter converting a later argument cannot dispose an own argument, which would fail the call
// after the first own moved, losing it.
func TestHostModuleOwnLentToCall(t *testing.T) {
	r, rh := lendRT(t)
	got := must(t)(r.RunString(`const a = new Res(), b = new Res();
let n, threw;
try {
  n = takeTwo(a, b, { get x() { try { b[Symbol.dispose](); } catch (e) { threw = e.message; } return 0; } });
} catch (e) { n = e.message; }
a[Symbol.dispose](); b[Symbol.dispose]();
[n, threw].join("|")`)).String()
	if got != "2|Resource error: Res is lent to a pending call" {
		t.Errorf("got %q", got)
	}
	if len(rh.live) != 0 || len(rh.dropped) != 0 {
		t.Errorf("reps %v left, %v dropped; want both taken by the host", rh.live, rh.dropped)
	}
}

// A move that fails, here on a Map.prototype.delete the guest replaced, drops the own arguments
// moved before it and leaves the others with their wrappers.
func TestHostModuleOwnMoveFails(t *testing.T) {
	r, rh := lendRT(t)
	got := must(t)(r.RunString(`const a = new Res(), b = new Res();
const del = Map.prototype.delete;
let k = 0, n;
Map.prototype.delete = function (x) { if (++k === 2) throw new Error("no delete"); return del.call(this, x); };
try { n = takeTwo(a, b, { x: 0 }); } catch (e) { n = e.message; }
Map.prototype.delete = del;
b[Symbol.dispose]();
n`)).String()
	if got != "no delete" {
		t.Errorf("got %q", got)
	}
	if rh.dropped[1] != 1 || rh.dropped[2] != 1 || len(rh.live) != 0 {
		t.Errorf("reps %v left, %v dropped; want both dropped once", rh.live, rh.dropped)
	}
}

// Results that fail to convert halfway drop the owned resources not reached, once.
func TestHostModuleResultsFailHalfway(t *testing.T) {
	r, rh := lendRT(t)
	if _, err := r.RunString(`makeTwo()`); err == nil {
		t.Fatal("a string result of 42 converted")
	}
	if rh.dropped[2] != 1 || rh.dropped[1] > 1 {
		t.Fatalf("drops %v, want rep 2 once (rep 1 is its wrapper's)", rh.dropped)
	}
}

// A borrow, here an async method's this, stays lent until the call settles: disposing it throws
// while the call is out, and works after.
func TestHostModuleAsyncBorrow(t *testing.T) {
	r, rh := lendRT(t)
	p := must(t)(r.RunString(`const r = new Res();
let threw;
const p = r.wait();
try { r[Symbol.dispose](); } catch (e) { threw = e.message; }
p.then((n) => { r[Symbol.dispose](); return [n, threw].join("|"); })`))
	if len(rh.out) != 1 {
		t.Fatalf("%d calls out, want 1", len(rh.out))
	}
	if err := rh.alive(uint32(1)); err != nil {
		t.Fatalf("while the call is out: %v", err)
	}
	rh.out[0]([]hostmod.Value{uint32(3)}, nil)
	if got := must(t)(r.Await(p, soon())).String(); got != "3|Resource error: Res is lent to a pending call" {
		t.Fatalf("got %q", got)
	}
	if rh.dropped[1] != 1 {
		t.Fatalf("drops %v, want rep 1 once", rh.dropped)
	}
}

// Owned results nobody receives are dropped once, with a context Close did not cancel: those of a
// done Close overtook, and of a done after Close, from another goroutine.
func TestHostModuleAsyncResultsAfterClose(t *testing.T) {
	r, rh := lendRT(t)
	must(t)(r.RunString(`open(); open()`))
	if len(rh.out) != 2 {
		t.Fatalf("%d calls out, want 2", len(rh.out))
	}
	rh.out[0]([]hostmod.Value{rh.mint()}, nil)
	r.Close()
	late, rep := rh.out[1], rh.mint()
	finished := make(chan struct{})
	go func() {
		late([]hostmod.Value{rep}, nil)
		close(finished)
	}()
	<-finished
	if rh.dropped[1] != 1 || rh.dropped[2] != 1 || len(rh.live) != 0 {
		t.Fatalf("reps %v left, %v dropped; want both dropped once", rh.live, rh.dropped)
	}
}

// Wrong registries are refused before any module exists.
func TestSetHostModulesRefuses(t *testing.T) {
	reg := hostmod.New()
	if err := reg.DefineSource("hostmod_all.wit", hostmodAllWIT); err != nil {
		t.Fatal(err)
	}
	if err := reg.Implement(allIface, "fail", func(context.Context, []hostmod.Value) ([]hostmod.Value, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	r := newRT(t)
	if err := r.SetHostModules(reg); err == nil || !strings.Contains(err.Error(), "lack implementations") {
		t.Fatalf("a partly implemented registry was accepted: %v", err)
	}
	ok, _ := allRegistry(t)
	if err := r.SetHostModules(ok); err != nil {
		t.Fatal(err)
	}
	if err := r.SetHostModules(ok); err != nil {
		t.Fatalf("setting the same registry again: %v", err)
	}
	other, _ := allRegistry(t)
	if err := r.SetHostModules(other); err == nil {
		t.Fatal("a second registry was accepted")
	}
}

func TestWithHostModules(t *testing.T) {
	reg, _ := allRegistry(t)
	r := newRT(t, WithHostModules(reg))
	if _, err := r.HostModuleExports(allIface); err != nil {
		t.Fatal(err)
	}
	other, _ := allRegistry(t)
	if err := r.SetHostModules(other); err == nil {
		t.Fatal("a second registry was accepted")
	}
}

// An async function returns a promise of its result (the implementation runs within the call).
func TestHostModuleAsync(t *testing.T) {
	reg := hostmod.New()
	if err := reg.DefineSource("a.wit", "package acme:a@1.0.0;\ninterface a {\n  twice: async func(v: u32) -> result<u32, string>;\n}"); err != nil {
		t.Fatal(err)
	}
	if err := reg.Implement("acme:a/a@1.0.0", "twice", func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
		if a[0].(uint32) == 0 {
			return []hostmod.Value{hostmod.ResultValue{IsErr: true, Payload: "zero"}}, nil
		}
		return []hostmod.Value{hostmod.ResultValue{Payload: 2 * a[0].(uint32)}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	r := newRT(t)
	if err := r.SetHostModules(reg); err != nil {
		t.Fatal(err)
	}
	r.SetModuleHost(mapHost(t, r, map[string]string{"/m.mjs": `import { twice } from "acme:a/a";
const p = twice(21);
export const out = [p instanceof Promise, await p, await twice(0).catch((e) => e.payload)].join("|");`}))
	p, err := r.ImportModule("", "/m.mjs", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.RunJobs(); err != nil {
		t.Fatal(err)
	}
	ns := r.view(r.vm.PromiseResult(p.v))
	if got := must(t)(ns.Get("out")).String(); got != "true|42|zero" {
		t.Fatalf("out = %q", got)
	}
}

const laterIface = "acme:later/later@1.0.0"

// laterRT is a Runtime whose globals twice and Box are acme:later's, twice implemented by f.
func laterRT(t *testing.T, f hostmod.AsyncFunc, opts ...Option) *Runtime {
	t.Helper()
	reg := hostmod.New()
	if err := reg.DefineSource("later.wit", `package acme:later@1.0.0;
interface later {
  resource box {
    count: static async func() -> u32;
  }
  twice: async func(v: u32) -> u32;
}`); err != nil {
		t.Fatal(err)
	}
	if err := reg.ImplementAsync(laterIface, "twice", f); err != nil {
		t.Fatal(err)
	}
	if err := reg.ImplementAsync(laterIface, "[static]box.count", func(_ context.Context, _ []hostmod.Value, done func([]hostmod.Value, error)) {
		done([]hostmod.Value{uint32(7)}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	r := newRT(t, append(opts, WithHostModules(reg))...)
	ex, err := r.HostModuleExports(laterIface)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"twice", "Box"} {
		if err := r.Set(name, ex[name]); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func soon() time.Time { return time.Now().Add(10 * time.Second) }

// Two calls are out at once while the program runs on, and settle when another goroutine says so.
func TestHostModuleAsyncFuncLater(t *testing.T) {
	calls := make(chan func(), 2)
	r := laterRT(t, func(_ context.Context, args []hostmod.Value, done func([]hostmod.Value, error)) {
		v := args[0].(uint32)
		calls <- func() { done([]hostmod.Value{2 * v}, nil) }
	})
	all := must(t)(r.RunString(`globalThis.order = [];
const a = twice(1), b = twice(2);
a.then((v) => order.push("a" + v));
b.then((v) => order.push("b" + v));
order.push("on");
Promise.all([a, b])`))
	if len(calls) != 2 {
		t.Fatalf("%d calls out, want 2", len(calls))
	}
	a, b := <-calls, <-calls
	go func() { b(); a() }()
	if got := must(t)(r.Await(all, soon())).String(); got != "2,4" {
		t.Fatalf("results %q", got)
	}
	if got := must(t)(r.RunString(`order.join()`)).String(); got != "on,b4,a2" {
		t.Fatalf("order %q", got)
	}
}

// done may come before the AsyncFunc returns, an error rejects with an Error, and a resource's
// static function may be an AsyncFunc.
func TestHostModuleAsyncFuncSettles(t *testing.T) {
	r := laterRT(t, func(_ context.Context, args []hostmod.Value, done func([]hostmod.Value, error)) {
		v := args[0].(uint32)
		if v == 0 {
			go done(nil, errors.New("zero"))
			return
		}
		done([]hostmod.Value{2 * v}, nil)
	})
	p := must(t)(r.RunString(`Promise.all([twice(21), twice(0).catch((e) => e instanceof Error && e.message), Box.count()])`))
	if got := must(t)(r.Await(p, soon())).String(); got != "42,zero,7" {
		t.Fatalf("got %q", got)
	}
}

// The time a call is out does not count against WithTimeout.
func TestHostModuleAsyncFuncOutlivesTimeout(t *testing.T) {
	r := laterRT(t, func(_ context.Context, args []hostmod.Value, done func([]hostmod.Value, error)) {
		v := args[0].(uint32)
		time.AfterFunc(time.Second, func() { done([]hostmod.Value{2 * v}, nil) })
	}, WithTimeout(500*time.Millisecond))
	p := must(t)(r.RunString(`const p = twice(4); for (let i = 0; i < 3e4; i++); p`))
	if got := must(t)(r.Await(p, soon())).String(); got != "8" {
		t.Fatalf("got %q", got)
	}
}

// What settling a call ran into reaches Await: here a reaction that ran past the timeout.
func TestHostModuleAsyncFuncSettleError(t *testing.T) {
	r := laterRT(t, func(_ context.Context, args []hostmod.Value, done func([]hostmod.Value, error)) {
		go done([]hostmod.Value{uint32(2)}, nil)
	}, WithTimeout(100*time.Millisecond))
	p := must(t)(r.RunString(`const p = twice(1); p.then(() => { for (;;); }); p`))
	if _, err := r.Await(p, soon()); !errors.Is(err, ErrTimeout) {
		t.Fatalf("Await: %v, want ErrTimeout", err)
	}
}

// Close cancels the context of a call still out, and its done afterwards does nothing.
func TestHostModuleAsyncFuncClose(t *testing.T) {
	var ctx context.Context
	var done func([]hostmod.Value, error)
	r := laterRT(t, func(c context.Context, _ []hostmod.Value, d func([]hostmod.Value, error)) { ctx, done = c, d })
	must(t)(r.RunString(`twice(1)`))
	r.Close()
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("Close left the call's context live")
	}
	done([]hostmod.Value{uint32(2)}, nil)
}
