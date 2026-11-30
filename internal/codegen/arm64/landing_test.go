//go:build arm64

package arm64

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/samyfodil/warp/internal/jitcore"
)

// TestGetterLanding: a property read's landing starts jitcore.GetterLanding from the B its kernel
// returns to, and the handoff is the instruction after that B, where HANDOFF goes.
func TestGetterLanding(t *testing.T) {
	var tm tmpl
	tm.callLanding(jitcore.HandGetProp, jitcore.Ops(5, 2, 3, 0), 5)
	ret := -1
	for i := 0; i+4 <= len(tm.a.buf); i += 4 {
		if binary.LittleEndian.Uint32(tm.a.buf[i:])&0x9F00001F == 0x10000011 { // adr x17
			ret = i + 8
		}
	}
	var copyTo tmpl
	copyTo.outSlotTo(5)
	if ret < 0 || !bytes.HasPrefix(tm.a.buf[ret+jitcore.GetterLanding:], copyTo.a.buf) {
		t.Fatalf("no out-slot copy %d past the return %d: % x", jitcore.GetterLanding, ret, tm.a.buf)
	}
	var stub tmpl
	stub.handoff()
	if !bytes.HasPrefix(tm.a.buf[ret+4:], stub.a.buf[:4]) {
		t.Fatalf("no handoff after the return's B: % x", tm.a.buf)
	}
}
