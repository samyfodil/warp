package runtime

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestRegExpSubjectCopyPolls checks that a String subject is copied out of the arena polling: an
// interrupt pending as the copy starts stops it after its first block, and with none the copy is the
// string.
func TestRegExpSubjectCopyPolls(t *testing.T) {
	vm := kbuildVM(t)
	big := coreEval(t, vm, `"é".repeat(1 << 18)`)
	vm.Interrupt()
	_, err := vm.reSubjectText(big)
	vm.ClearInterrupt()
	if !errors.Is(err, ErrInterrupted) {
		t.Fatalf("err = %v, want ErrInterrupted", err)
	}
	s, err := vm.reSubjectText(big)
	if err != nil || s != strings.Repeat("é", 1<<18) {
		t.Fatalf("the copy is %d bytes (%v), want %d", len(s), err, 2<<18)
	}
}

// TestMatchAllCopiesItsSubjectOnce checks that a matchAll iterator knows its string by its cell from
// one step to the next: a thousand steps over a 256 KB subject copy it out of the arena about once,
// not once a step.
func TestMatchAllCopiesItsSubjectOnce(t *testing.T) {
	vm := New(mem.New(64<<20, 1<<16))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	coreEval(t, vm, `var it = "ab".repeat(1 << 17).matchAll(/a/g); it.next()`)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	coreEval(t, vm, `for (var i = 0; i < 1000; i++) it.next()`)
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > 16<<20 {
		t.Fatalf("a thousand steps allocated %d bytes of Go memory, want under 16 MB", got)
	}
}
