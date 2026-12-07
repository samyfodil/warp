package runtime

import (
	"errors"
	"strings"
	"testing"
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
