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
