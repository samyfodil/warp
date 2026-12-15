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
