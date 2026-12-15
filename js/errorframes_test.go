package js

import (
	"strings"
	"testing"
)

// ErrorFrames are the frames of an error's stack: once Error.captureStackTrace took them again
// elsewhere, those, as V8 replaces an error's frames, not the ones it was made with.
//
// Ablate: read only the [[ErrorData]] trace in VM.ErrorStackFrames.
func TestErrorFramesAfterCapture(t *testing.T) {
	r := newRT(t)
	e, err := r.RunString(`
function made() { return new Error("x"); }
function taken(e) { Error.captureStackTrace(e); return e; }
taken(made());
`)
	if err != nil {
		t.Fatal(err)
	}
	frames, ok := r.ErrorFrames(e)
	if !ok {
		t.Fatal("ErrorFrames: not an error")
	}
	if !strings.Contains(frames, "at taken ") || strings.Contains(frames, "at made ") {
		t.Errorf("ErrorFrames after captureStackTrace = %q, want taken's frames", frames)
	}
}

// A getter that throws while an object pattern reads the source puts the destructuring frame where
// V8 does: at the property's target, or its key expression when computed, in every kind of pattern.
// The script and answers are node 23.11.1's.
func TestDestructureLoadPosition(t *testing.T) {
	r := newRT(t)
	v, err := r.RunScript("zdpos.js", `const o = { get a() { throw new Error('a'); }, get 0() { throw new Error('0'); }, get s() { throw new Error('s'); }, b: { get c() { throw new Error('c'); } } };
const at = (f) => { try { f(); } catch (e) { return e.stack.split('\n')[2].trim().replace(/.*zdpos.js:/, ''); } };
const k = 'a';
const cases = {
  shorthand: () => { const {a} = o; },
  renamed: () => { const {a: x} = o; },
  spaced: () => { const {  a  :  x  } = o; },
  computed: () => { const {[k]: x} = o; },
  dflt: () => { const {a = 1} = o; },
  nested: () => { const {b: {c}} = o; },
  second: () => { const {s: y, a} = o; },
  assign: () => { let x; ({a: x} = o); },
  member: () => { const t = {}; ({a: t.q} = o); },
  index: () => { const {0: x} = o; },
  str: () => { const {'s': x} = o; },
  param: () => { (function ({a}) {})(o); },
  arrowParam: () => { (({a}) => {})(o); },
  forOf: () => { for (const {a} of [o]) {} },
  rest: () => { const {a, ...r} = o; },
  catchP: () => { try { throw o; } catch ({a}) {} },
};
Object.entries(cases).map(([n, f]) => n + " " + at(f)).join(" | ");
`)
	if err != nil {
		t.Fatal(err)
	}
	want := "shorthand 5:29) | renamed 6:30) | spaced 7:34) | computed 8:29) | dflt 9:24) | nested 10:30) | second 11:29) | " +
		"assign 12:31) | member 13:38) | index 14:28) | str 15:28) | param 16:30 | arrowParam 17:26 | forOf 18:30) | rest 19:24) | catchP 20:44)"
	if got := v.String(); got != want {
		t.Errorf("destructuring load positions:\n got %s\nwant %s", got, want)
	}
}

// A stack trace names a method call's receiver as V8 does once its prototype changed: by the
// constructor `new` made it with (its map's, which a prototype transition keeps), and by its chain
// when no base constructor made it. The answers are node 23.11.1's.
//
// Ablate: drop the keepCtorName call in ordinarySetProto.
func TestReceiverNameAfterSetPrototype(t *testing.T) {
	r := newRT(t)
	v, err := r.RunString(`
const at = (s) => s.split("\n")[1].trim().split(" (")[0];
class Channel { constructor() { this.n = 1; } }
class Active { m() { return at(new Error().stack); } }
const out = [];
const c = new Channel(); Object.setPrototypeOf(c, Active.prototype); out.push(c.m());
const l = { a: 1 }; Object.setPrototypeOf(l, Active.prototype); out.push(l.m());
const c2 = new Channel(); Object.setPrototypeOf(c2, Active.prototype); Object.setPrototypeOf(c2, Object.prototype);
c2.m = Active.prototype.m; out.push(c2.m());
const c3 = new Channel(); c3.__proto__ = Active.prototype; out.push(c3.m());
const c4 = new Channel(); Object.setPrototypeOf(c4, null); c4.m = Active.prototype.m; out.push(c4.m());
function F() {} const f = new F(); Object.setPrototypeOf(f, Active.prototype); out.push(f.m());
const d = Object.create(null); Object.setPrototypeOf(d, Active.prototype); out.push(d.m());
class Sub extends Channel {} const s = new Sub(); Object.setPrototypeOf(s, Active.prototype); out.push(s.m());
out.join(" | ");
`)
	if err != nil {
		t.Fatal(err)
	}
	want := "at Channel.m | at Active.m | at Channel.m | at Channel.m | at Channel.m | at F.m | at Active.m | at Active.m"
	if got := v.String(); got != want {
		t.Errorf("receiver names after setPrototypeOf:\n got %s\nwant %s", got, want)
	}
}

// ViewBuffer is the buffer a view is over, a detached one too, where ViewInfo has none.
func TestViewBufferDetached(t *testing.T) {
	r := newRT(t)
	ab, err := r.RunString(`var ab = new ArrayBuffer(4), u = new Uint8Array(ab); ab`)
	if err != nil {
		t.Fatal(err)
	}
	u, err := r.RunString(`ab.transfer(); u`)
	if err != nil {
		t.Fatal(err)
	}
	buf, ok := r.ViewBuffer(u)
	if !ok || !buf.StrictEquals(ab) {
		t.Fatalf("ViewBuffer = %v, %v; want the view's ArrayBuffer", buf, ok)
	}
	if !r.WasDetached(buf) {
		t.Error("WasDetached(ViewBuffer(u)) = false after transfer")
	}
	if _, _, _, ok := r.ViewInfo(u); ok {
		t.Error("ViewInfo of a view over a detached buffer: ok")
	}
	if _, ok := r.ViewBuffer(ab); ok {
		t.Error("ViewBuffer of an ArrayBuffer: ok")
	}
}
