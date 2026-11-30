//go:build amd64

package amd64

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/samyfodil/warp/internal/jitcore"
)

// TestGetterLanding: a property read's landing starts jitcore.GetterLanding from where its kernel
// returns, and the handoff is the jitcore.HandoffLen bytes before that return, where HANDOFF goes.
func TestGetterLanding(t *testing.T) {
	var tm tmpl
	tm.callLanding(jitcore.HandGetProp, jitcore.Ops(5, 2, 3, 0), 5)
	ok := 7 + int(int32(binary.LittleEndian.Uint32(tm.a.buf[3:])))
	var copyTo tmpl
	copyTo.outSlotTo(5)
	if at := ok + jitcore.GetterLanding; !bytes.HasPrefix(tm.a.buf[at:], copyTo.a.buf) {
		t.Fatalf("no out-slot copy at the landing %d: % x", at, tm.a.buf)
	}
	if h := ok - jitcore.HandoffLen; tm.a.buf[h] != 0x48 || tm.a.buf[h+1] != 0xB8 || tm.a.buf[ok-1] != 0xC3 || ok != len(tm.a.buf) {
		t.Fatalf("no handoff before the return %d: % x", ok, tm.a.buf)
	}
}
