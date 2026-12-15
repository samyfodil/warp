package js

import (
	"testing"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/wtf8"
)

// fastEncodeIntoSrc runs TextEncoder.prototype.encodeInto cases through te; fastEncodeIntoWant is
// what node v26.0.0 prints for them with te = new TextEncoder().
const fastEncodeIntoSrc = "(function(){\nvar out = [];\nfunction show(u) { return Array.prototype.join.call(u, \",\"); }\nfunction enc(s, u) { var r = te.encodeInto(s, u); return r.read + \"/\" + r.written; }\nvar u = new Uint8Array(32);\nfor (var i = 0; i < 300; i++) enc(\"hello world, abc\" + (i % 3), u);\nout.push(enc(\"hello world, abc\", u), show(u.subarray(0, 18)));\nout.push(enc(\"abc\", new Uint8Array(2)), enc(\"\", new Uint8Array(2)), enc(\"abcdefghijklmnopqrstuvwxyz0123456789\", new Uint8Array(20)));\nvar e = new Uint8Array(10); out.push(enc(\"\\ud800x\\udc00\", e), show(e));\nout.push(enc(\"\\u00e9\\ud83d\\ude00a\", new Uint8Array(5)), enc(\"\\u00e9\\ud83d\\ude00a\", new Uint8Array(6)), enc(\"\\u00e9\\ud83d\\ude00a\", new Uint8Array(7)));\nvar a8 = new Uint8Array(16); out.push(enc(\"ab\\u00e9\\u4e2d\\ud83d\\ude00z\\udbff\", a8), show(a8));\nvar b = new Uint8Array(8); out.push(enc(\"xy\", b.subarray(3)), show(b));\nvar p = new Uint8Array(3); out.push(enc(\"\\u4e2d\\u4e2d\", p), enc(\"a\\u4e2d\", p), enc(\"\\u00e9\\u00e9\", p), enc(\"ab\\u00e9\", p));\nvar r = te.encodeInto(\"ab\", new Uint8Array(4)); out.push(Object.keys(r).join(), Object.getPrototypeOf(r) === Object.prototype, JSON.stringify(r));\nr.read = 7; out.push(JSON.stringify(r), delete r.written, JSON.stringify(Object.getOwnPropertyDescriptor(r, \"read\")));\nvar rope = \"abc\"; for (var k = 0; k < 5; k++) rope += \"defgh\" + k; out.push(enc(rope, new Uint8Array(64)));\ntry { te.encodeInto(\"x\", new Int8Array(4)); out.push(\"no\"); } catch (x) { out.push(x.constructor.name); }\ntry { te.encodeInto(1, new Uint8Array(4)); out.push(\"no\"); } catch (x) { out.push(x.constructor.name); }\ntry { te.encodeInto.call({}, \"x\", new Uint8Array(4)); out.push(\"no\"); } catch (x) { out.push(x.constructor.name); }\ntry { te.encodeInto(\"x\"); out.push(\"no\"); } catch (x) { out.push(x.constructor.name); }\nvar rab = new Uint8Array(new ArrayBuffer(8, {maxByteLength: 16})); out.push(enc(\"abcdef\", rab));\ntry { te.encodeInto(\"x\", new Uint8ClampedArray(4)); out.push(\"no\"); } catch (x) { out.push(x.constructor.name); }\nvar ab = new ArrayBuffer(4); var dv = new Uint8Array(ab); ab.transfer(); out.push(enc(\"abc\", dv));\nvar big = new Uint8Array(1000); var s = \"\"; for (var k = 0; k < 100; k++) s += \"x\\u00e9yz\\u4e2d\"; out.push(enc(s, big), big[997], big[998], big[999]);\nreturn out.join(\"\\n\");\n})()"

// fastEncodeSrc runs TextEncoder.prototype.encode cases through te; fastEncodeWant is what node
// v26.0.0 prints for them with te = new TextEncoder().
const fastEncodeSrc = "(function(){\nvar out = [];\nfunction show(u) { return Array.prototype.join.call(u, \",\"); }\nfor (var i = 0; i < 300; i++) te.encode(\"abc\" + i);\nvar cases = [\"\", \"a\", \"hello world, abc\", \"\\u00e9\", \"\\ud83d\\ude00\", \"\\ud800\", \"x\\udc00y\", \"ab\\u00e9\\u4e2d\\ud83d\\ude00z\\udbff\", \"0123456789abcdefghij\\u00e9\"];\nfor (var s of cases) { var u = te.encode(s); out.push(u.length + \":\" + show(u)); }\nvar u = te.encode(\"abcdef\");\nout.push(Object.getPrototypeOf(u) === Uint8Array.prototype, u.buffer instanceof ArrayBuffer, u.buffer.byteLength, u.byteOffset, Object.getPrototypeOf(u.buffer) === ArrayBuffer.prototype, u.buffer.resizable, ArrayBuffer.isView(u));\nu[0] = 65; out.push(show(new Uint8Array(u.buffer)));\nvar rope = \"abc\"; for (var k = 0; k < 5; k++) rope += \"defgh\" + k; out.push(te.encode(rope).length);\nout.push(te.encode(\"x\".repeat(5000)).length, te.encode(\"y\".repeat(4096)).length, te.encode(\"\\u00e9\".repeat(2048)).length);\nout.push(te.encode(12).length, te.encode().length, te.encode({toString(){return \"zz\"}}).length);\nvar bufs = []; for (var i = 0; i < 200; i++) bufs.push(te.encode(\"buf\" + i)); out.push(show(bufs[150]), bufs[199].buffer !== bufs[198].buffer);\nvar u2 = te.encode(\"hello\"); u2.buffer.transfer(); out.push(u2.length);\nout.push(JSON.stringify(Object.getOwnPropertyNames(te.encode(\"a\"))));\ntry { te.encode.call({}, \"x\"); out.push(\"no\"); } catch (e) { out.push(e.constructor.name); }\nreturn out.join(\"\\n\");\n})()"

const fastEncodeWant = "0:\n1:97\n16:104,101,108,108,111,32,119,111,114,108,100,44,32,97,98,99\n2:195,169\n4:240,159,152,128\n3:239,191,189\n5:120,239,191,189,121\n15:97,98,195,169,228,184,173,240,159,152,128,122,239,191,189\n22:48,49,50,51,52,53,54,55,56,57,97,98,99,100,101,102,103,104,105,106,195,169\ntrue\ntrue\n6\n0\ntrue\nfalse\ntrue\n65,98,99,100,101,102\n33\n5000\n4096\n4096\n2\n0\n2\n98,117,102,49,53,48\ntrue\n0\n[\"0\"]\nTypeError"

const fastEncodeIntoWant = "16/16\n104,101,108,108,111,32,119,111,114,108,100,44,32,97,98,99,50,0\n2/2\n0/0\n20/20\n3/7\n239,191,189,120,239,191,189,0,0,0\n1/2\n3/6\n4/7\n8/15\n97,98,195,169,228,184,173,240,159,152,128,122,239,191,189,0\n2/2\n0,0,0,120,121,0,0,0\n1/3\n1/1\n1/2\n2/2\nread,written\ntrue\n{\"read\":2,\"written\":2}\n{\"read\":7,\"written\":2}\ntrue\n{\"value\":7,\"writable\":true,\"enumerable\":true,\"configurable\":true}\n33/33\nTypeError\nTypeError\nTypeError\nTypeError\n6/6\nTypeError\n0/0\n500/800\n0\n0\n0"

// TestFastEncodeInto: a host function with FastEncodeInto answers as its Go function does, on machine
// code (where the fast path answers the hot calls, so the Go function runs for few of the 300) and on
// the bytecode tier: ASCII, two-, three- and four-byte sequences, lone surrogates, destinations that
// cut a sequence, a subarray, a rope, the answer an ordinary object; and what hands off: another
// typed array kind, a source that is not a string, an unbranded receiver, a resizable or detached
// buffer.
func TestFastEncodeInto(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			brand := NewPrivate("encoder")
			calls := 0
			fn, err := r.NewMethod("encodeInto", 2, func(call FunctionCall) (Value, error) {
				calls++
				if !call.This.HasPrivate(brand) {
					return Value{}, r.ThrowTypeError("not an encoder")
				}
				src, dest := call.Argument(0), call.Argument(1)
				if !src.IsString() || r.TypedArrayName(dest) != "Uint8Array" {
					return Value{}, r.ThrowTypeError("bad arguments")
				}
				str, err := src.ToString()
				if err != nil {
					return Value{}, err
				}
				buf, _ := r.Bytes(dest)
				read, written := 0, 0
				for i := 0; i < len(str); {
					c, n := wtf8.DecodeRuneInString(str[i:])
					units := 1
					if c >= 0x10000 {
						units = 2
					}
					if c >= 0xD800 && c <= 0xDFFF {
						c = utf8.RuneError
					}
					size := utf8.RuneLen(c)
					if written+size > len(buf) {
						break
					}
					utf8.EncodeRune(buf[written:], c)
					written += size
					read += units
					i += n
				}
				o, err := r.NewObject()
				if err != nil {
					return Value{}, err
				}
				if err := o.Set("read", read); err != nil {
					return Value{}, err
				}
				return o, o.Set("written", written)
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.SetFastPath(fn, FastEncodeInto, FastPathData{Brand: brand, Keys: []string{"read", "written"}}); err != nil {
				t.Fatal(err)
			}
			te, err := r.NewObject()
			if err != nil {
				t.Fatal(err)
			}
			yes, err := r.ToValue(true)
			if err != nil {
				t.Fatal(err)
			}
			if err := te.SetPrivate(brand, yes); err != nil {
				t.Fatal(err)
			}
			if err := te.Set("encodeInto", fn); err != nil {
				t.Fatal(err)
			}
			if err := r.Set("te", te); err != nil {
				t.Fatal(err)
			}
			got, err := r.RunScript("enc.js", fastEncodeIntoSrc)
			if err != nil {
				t.Fatal(err)
			}
			if s := got.String(); s != fastEncodeIntoWant {
				t.Fatalf("got\n%s\nwant\n%s", s, fastEncodeIntoWant)
			}
			if tier.opts == nil && calls > 100 {
				t.Fatalf("the Go function ran %d times: the fast path did not answer", calls)
			}
		})
	}
}

// TestFastValidateFunction: FastValidateFunction answers undefined for a function, a class and a
// bound function on machine code, the Go function running for the rest (its throw) and for few of the
// hot calls.
func TestFastValidateFunction(t *testing.T) {
	r := newRT(t)
	calls := 0
	fn, err := r.NewMethod("validateFunction", 2, func(call FunctionCall) (Value, error) {
		calls++
		if !call.Argument(0).IsFunction() {
			return Value{}, r.ThrowTypeError("not a function")
		}
		return Value{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetFastPath(fn, FastValidateFunction, FastPathData{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("validateFunction", fn); err != nil {
		t.Fatal(err)
	}
	got, err := r.RunScript("v.js", `(function(){
var out = [], f = function(){}, fs = [f, class {}, f.bind(null), Math.max, async function(){}];
for (var i = 0; i < 500; i++) out[0] = validateFunction(fs[i % fs.length], "cb");
for (const x of [1, "s", {}, null, undefined, new Proxy(f, {})]) {
	try { out.push(String(validateFunction(x, "cb"))); } catch (e) { out.push(e.constructor.name); }
}
try { out.push(String(validateFunction())); } catch (e) { out.push(e.constructor.name); }
return String(out[0]) + "," + out.slice(1).join();
})()`)
	if err != nil {
		t.Fatal(err)
	}
	if s := got.String(); s != "undefined,TypeError,TypeError,TypeError,TypeError,TypeError,undefined,TypeError" {
		t.Fatalf("got %s", s)
	}
	if calls > 100 {
		t.Fatalf("the Go function ran %d times: the fast path did not answer", calls)
	}
}

// TestFastEncode: a host function with FastEncode answers as its Go function does, on machine code
// (the Go function running for few of the hot calls) and on the bytecode tier: empty, ASCII, two-,
// three- and four-byte sequences, lone surrogates, a rope, the answer a Uint8Array of its own fresh
// ArrayBuffer; and what hands off: a source past 4,096 bytes, one that is not a string, no source, an
// unbranded receiver.
func TestFastEncode(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			brand := NewPrivate("encoder")
			u8, err := r.Get("Uint8Array")
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			fn, err := r.NewMethod("encode", 0, func(call FunctionCall) (Value, error) {
				calls++
				if !call.This.HasPrivate(brand) {
					return Value{}, r.ThrowTypeError("not an encoder")
				}
				str := ""
				if in := call.Argument(0); !in.IsUndefined() {
					var err error
					if str, err = in.ToString(); err != nil {
						return Value{}, err
					}
				}
				var b []byte
				for i := 0; i < len(str); {
					c, n := wtf8.DecodeRuneInString(str[i:])
					if c >= 0xD800 && c <= 0xDFFF {
						c = utf8.RuneError
					}
					b = utf8.AppendRune(b, c)
					i += n
				}
				ab, err := r.NewArrayBuffer(b)
				if err != nil {
					return Value{}, err
				}
				return r.New(u8, ab)
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.SetFastPath(fn, FastEncode, FastPathData{Brand: brand}); err != nil {
				t.Fatal(err)
			}
			te, err := r.NewObject()
			if err != nil {
				t.Fatal(err)
			}
			yes, err := r.ToValue(true)
			if err != nil {
				t.Fatal(err)
			}
			if err := te.SetPrivate(brand, yes); err != nil {
				t.Fatal(err)
			}
			if err := te.Set("encode", fn); err != nil {
				t.Fatal(err)
			}
			if err := r.Set("te", te); err != nil {
				t.Fatal(err)
			}
			got, err := r.RunScript("encode.js", fastEncodeSrc)
			if err != nil {
				t.Fatal(err)
			}
			if s := got.String(); s != fastEncodeWant {
				t.Fatalf("got\n%s\nwant\n%s", s, fastEncodeWant)
			}
			if tier.opts == nil && calls > 100 {
				t.Fatalf("the Go function ran %d times: the fast path did not answer", calls)
			}
		})
	}
}

// fastTraceSyncSetup builds what FastTraceSync reads, in script: an inactive and an active channel
// prototype, a tracing channel prototype whose hasSubscribers getter asks the five channels, and mk,
// a tracing channel of five inactive channels (or the channels given). The prototypes have node's
// methods, more than an object literal's cell holds.
const fastTraceSyncSetup = `
var names = ["start", "end", "asyncStart", "asyncEnd", "error"];
var NeverP = {constructor: 0, subscribe: 0, unsubscribe: 0, bindStore: 0, unbindStore: 0};
Object.defineProperty(NeverP, "hasSubscribers", {get: function () { return false; }, configurable: true});
NeverP.publish = 0; NeverP.runStores = 0;
var ActiveP = {}; Object.defineProperty(ActiveP, "hasSubscribers", {get: function () { return true; }, configurable: true});
var TCP = {constructor: 0}; Object.defineProperty(TCP, "hasSubscribers", {get: function () {
	var v; for (var i = 0; i < 5; i++) { var c = this[names[i]]; v = c == null ? undefined : c.hasSubscribers; if (v) return v; } return v;
}, configurable: true});
TCP.subscribe = 0; TCP.unsubscribe = 0; TCP.tracePromise = 0; TCP.traceCallback = 0;
function mkch() { var c = Object.create(NeverP); c._subscribers = undefined; c._stores = undefined; c.name = "x"; return c; }
function mk(chs) { var t = Object.create(TCP); for (var i = 0; i < 5; i++) Object.defineProperty(t, names[i], {value: chs ? chs[i] : mkch()}); return t; }
[TCP, Object.getOwnPropertyDescriptor(TCP, "hasSubscribers").get, NeverP, Object.getOwnPropertyDescriptor(NeverP, "hasSubscribers").get];
`

// TestFastTraceSync: a traceSync host function with FastTraceSync calls fn directly while no channel
// has subscribers, on machine code (the Go function running for few of the hot calls) and on the
// bytecode tier: thisArg and the arguments past the context, fewer than three arguments, null
// channels; and what the Go function answers: a fn that is not a JavaScript function, an active
// channel, a channel's own hasSubscribers, a receiver with another property, a replaced getter.
func TestFastTraceSync(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			setup, err := r.RunScript("setup.js", fastTraceSyncSetup)
			if err != nil {
				t.Fatal(err)
			}
			var vals []Value
			for i := 0; i < 4; i++ {
				v, err := setup.GetKey(r.Number(float64(i)))
				if err != nil {
					t.Fatal(err)
				}
				vals = append(vals, v)
			}
			calls := 0
			fn, err := r.NewMethod("traceSync", 1, func(call FunctionCall) (Value, error) {
				calls++
				has, err := call.This.Get("hasSubscribers")
				if err != nil {
					return Value{}, err
				}
				var rest []Value
				if len(call.Arguments) > 3 {
					rest = call.Arguments[3:]
				}
				if has.ToBoolean() {
					return r.ToValue("traced")
				}
				if !call.Argument(0).IsFunction() {
					return Value{}, r.ThrowTypeError("not a function")
				}
				return call.Argument(0).Call(call.Argument(2), rest...)
			})
			if err != nil {
				t.Fatal(err)
			}
			keys := []string{"start", "end", "asyncStart", "asyncEnd", "error", "hasSubscribers"}
			if err := r.SetFastPath(fn, FastTraceSync, FastPathData{Keys: keys, Values: vals}); err != nil {
				t.Fatal(err)
			}
			if err := vals[0].Set("traceSync", fn); err != nil {
				t.Fatal(err)
			}
			got, err := r.RunScript("trace.js", `(function(){
"use strict";
var out = [], tc = mk();
function f() { return [this === undefined ? "u" : String(this), arguments.length].concat(Array.prototype.slice.call(arguments)).join(); }
var n = 0; for (var i = 0; i < 300; i++) n += tc.traceSync(function (a, b) { return a + b; }, undefined, null, i, 1);
out.push(n, tc.traceSync(f), tc.traceSync(f, {}), tc.traceSync(f, {}, "t"), tc.traceSync(f, {}, 7, "a", "b"));
out.push(mk([null, undefined, mkch(), null, mkch()]).traceSync(f, 0, "x", 1));
out.push(tc.traceSync(Math.max, {}, null, 3, 9), tc.traceSync(f.bind("b"), {}, null, 1));
try { tc.traceSync(1); out.push("no"); } catch (e) { out.push(e.constructor.name); }
var a = mk(); Object.setPrototypeOf(a.end, ActiveP); out.push(a.traceSync(f, {}, null));
var o = mk(); Object.defineProperty(o.error, "hasSubscribers", {value: 1}); out.push(o.traceSync(f, {}, null));
var x = mk(); x.extra = 1; out.push(x.traceSync(f, {}, null, 5));
var s = mk(); s.start.hasSubscribers2 = 1; out.push(s.traceSync(f, {}, null, 6));
Object.defineProperty(TCP, "hasSubscribers", {get: function () { return true; }}); out.push(tc.traceSync(f, {}, null));
return out.join(" | ");
})()`)
			if err != nil {
				t.Fatal(err)
			}
			const want = "45150 | u,0 | u,0 | t,0 | 7,2,a,b | x,1,1 | 9 | b,1,1 | TypeError | traced | traced | null,1,5 | null,1,6 | traced"
			if s := got.String(); s != want {
				t.Fatalf("got  %s\nwant %s", s, want)
			}
			if tier.opts == nil && calls > 100 {
				t.Fatalf("the Go function ran %d times: the fast path did not answer", calls)
			}
		})
	}
}

// TestCallFrameFastPath: a traceSync host function given a call frame (SetCallFrame) shows that
// frame, with its receiver, under the function it calls on machine code, where FastTraceSync calls
// it in place, as on the bytecode tier, where its Go makes the call in the frame.
//
// Ablate: drop the callFrame emit in walkStack's chain (the native tier fails).
func TestCallFrameFastPath(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			setup, err := r.RunScript("setup.js", fastTraceSyncSetup)
			if err != nil {
				t.Fatal(err)
			}
			var vals []Value
			for i := 0; i < 4; i++ {
				v, err := setup.GetKey(r.Number(float64(i)))
				if err != nil {
					t.Fatal(err)
				}
				vals = append(vals, v)
			}
			site := r.FrameSite("traceSync", "node:x", 322, 14)
			calls := 0
			fn, err := r.NewMethod("traceSync", 1, func(call FunctionCall) (Value, error) {
				calls++
				var res Value
				err := r.InFrame(site, call.This, func() error {
					var err error
					res, err = call.Argument(0).Call(call.Argument(2))
					return err
				})
				return res, err
			})
			if err != nil {
				t.Fatal(err)
			}
			keys := []string{"start", "end", "asyncStart", "asyncEnd", "error", "hasSubscribers"}
			if err := r.SetFastPath(fn, FastTraceSync, FastPathData{Keys: keys, Values: vals}); err != nil {
				t.Fatal(err)
			}
			if err := r.SetCallFrame(fn, site); err != nil {
				t.Fatal(err)
			}
			if err := vals[0].Set("traceSync", fn); err != nil {
				t.Fatal(err)
			}
			got, err := r.RunScript("trace.js", `(function(){
"use strict";
var tc = mk(), out = [];
function below(s) { var l = s.split("\n"); return l[2].trim() + (l[3].indexOf("traceSync") < 0 ? "" : " twice"); }
function body() { return below(new Error().stack); }
var s; for (var i = 0; i < 300; i++) s = tc.traceSync(body);
out.push(s);
var a = mk([null, null, null, null, Object.create(ActiveP)]); out.push(a.traceSync(body));
try { tc.traceSync(function boom() { throw new Error("x"); }); } catch (e) { out.push(below(e.stack)); }
out.push(below(tc.traceSync(function spread() { return new Error().stack; }, ...[{}, null])));
return out.join(" | ");
})()`)
			if err != nil {
				t.Fatal(err)
			}
			const want = "at Object.traceSync (node:x:322:14) | at Object.traceSync (node:x:322:14) | at Object.traceSync (node:x:322:14) | at Object.traceSync (node:x:322:14)"
			if s := got.String(); s != want {
				t.Fatalf("got  %s\nwant %s", s, want)
			}
			if tier.opts == nil && calls > 100 {
				t.Fatalf("the Go function ran %d times: the fast path did not answer", calls)
			}
		})
	}
}

// TestFastInstanceOf: a host function with FastInstanceOf answers its argument instanceof the function
// as its Go function does, on machine code (the Go function running for few of the hot calls) and on
// the bytecode tier: instances, a subclass's, Object.create's, primitives, null-prototype objects, a
// proxy, no argument, prototypes set later, and a Symbol.hasInstance defined later.
func TestFastInstanceOf(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			ctor, err := r.RunString("(class B {})")
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			fn, err := r.NewMethod("isB", 1, func(call FunctionCall) (Value, error) {
				calls++
				ok, err := r.InstanceOf(call.Argument(0), ctor)
				if err != nil {
					return Value{}, err
				}
				return r.ToValue(ok)
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.SetFastPath(fn, FastInstanceOf, FastPathData{Values: []Value{ctor}}); err != nil {
				t.Fatal(err)
			}
			if err := r.Set("isB", fn); err != nil {
				t.Fatal(err)
			}
			if err := r.Set("B", ctor); err != nil {
				t.Fatal(err)
			}
			got, err := r.RunScript("i.js", `(function(){
class C extends B {}
var out = [], n = 0, xs = [new B(), new C(), Object.create(B.prototype), {}, [], 1, "s", null, undefined, B, Object.create(null)];
for (var i = 0; i < 1100; i++) if (isB(xs[i % xs.length])) n++;
out.push(n);
for (const x of xs) out.push(isB(x));
out.push(isB(new Proxy(new B(), {})), isB(new Proxy({}, {getPrototypeOf() { return B.prototype; }})), isB());
var moved = new B(), plain = {};
Object.setPrototypeOf(moved, null);
Object.setPrototypeOf(plain, new C());
out.push(isB(moved), isB(plain), isB(Object.create(plain)));
Object.defineProperty(B, Symbol.hasInstance, {value: function (v) { return v === 7; }});
out.push(isB(7), isB(new B()));
return out.join();
})()`)
			if err != nil {
				t.Fatal(err)
			}
			want := "300,true,true,true,false,false,false,false,false,false,false,false,true,true,false,false,true,true,true,false"
			if s := got.String(); s != want {
				t.Fatalf("got  %s\nwant %s", s, want)
			}
			if tier.name == "native" && calls > 200 {
				t.Fatalf("the Go function ran %d times: the fast path did not answer", calls)
			}
		})
	}
}
