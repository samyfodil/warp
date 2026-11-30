package runtime

import (
	"math"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestExternalArrayBufferLowered: a lowered loop reading and writing a typed array over an external
// buffer reads and writes the embedder's bytes on every tier — the inline arms, which address bytes
// in the arena cell, must leave such a buffer to the service.
func TestExternalArrayBufferLowered(t *testing.T) {
	const src = `
		const u = new Uint8Array(ab);
		let sum = 0;
		for (let k = 0; k < 300; k++) {
			for (let i = 0; i < u.length; i++) { u[i] = (u[i] + 1) & 255; sum += u[i]; }
		}
		sum`
	p := compileProgram(t, src)
	run := func(opts ...Option) (float64, []byte, bool) {
		data := []byte{1, 2, 3, 4, 5, 6, 7, 8}
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		ab, err := v.NewExternalArrayBuffer(data)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("ab", ab); err != nil {
			t.Fatal(err)
		}
		r, err := v.Run()
		if err != nil {
			t.Fatalf("run (%v): %v", opts, err)
		}
		return math.Float64frombits(r.Payload), data, v.lastRanNative
	}
	bc, bcData, _ := run()
	nat, natData, ranNative := run(WithNative())
	if !ranNative {
		t.Fatal("the loop did not run native")
	}
	if bc != nat || string(bcData) != string(natData) {
		t.Fatalf("bytecode sum %v bytes %v, native sum %v bytes %v", bc, bcData, nat, natData)
	}
	if natData[0] != byte((1+300)%256) {
		t.Fatalf("the embedder's bytes are %v", natData)
	}
}
