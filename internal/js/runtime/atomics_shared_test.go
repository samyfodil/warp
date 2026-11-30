package runtime

// Real hardware atomics over an off-arena SharedArrayBuffer store, exercised by two (or eight) VMs on goroutines over one store, under -race: a single goroutine cannot tell a hardware atomic from a plain read-modify-write.
// Also carries the multi-agent helpers the waiter tests reuse.
// Each test carries an ABLATION note: what to break to watch it fail.

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// newAgent builds a VM over src with builtins installed — one "agent" for these tests. Caller Closes.
func newAgent(t *testing.T, src string) *VM {
	t.Helper()
	v := loadVM(t, mem.New(1<<21, 1<<16), src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	return v
}

// shareInto binds handle h into v's global scope as a SharedArrayBuffer object, adopting this VM's reference to the store; a hand-built stand-in for $262.agent's broadcast.
// The store, not the originating cell, is the source of truth.
func shareInto(t *testing.T, v *VM, h uint32, name string) {
	t.Helper()
	s := v.sabAdopt(h)
	if s == nil {
		t.Fatalf("could not adopt handle %d", h)
	}
	cell, err := v.mem.Alloc(value.TagArrayBuffer, value.ABSharedSize)
	if err != nil {
		t.Fatalf("alloc buffer cell: %v", err)
	}
	c := uint32(cell)
	flags := uint32(value.ABShared)
	if s.growable {
		flags |= value.ABResizable
	}
	v.writeU32(c, value.ABFlagsOff, flags)
	v.writeU32(c, value.ABMaxByteLenOff, s.maxByteLen)
	v.writeU32(c, value.ABHandleOff, h)
	obj, err := v.newObject()
	if err != nil {
		t.Fatalf("newObject: %v", err)
	}
	v.writeU32(obj.Ref(), value.ObjProtoOff, v.sharedArrayBufferProto)
	v.setObjInternal(obj.Ref(), c)
	if err := v.putGlobal(name, obj, false); err != nil {
		t.Fatalf("putGlobal(%s): %v", name, err)
	}
}

// newSharedStore allocates a store directly and returns its handle plus a release func — for tests
// that want a buffer with no originating VM at all.
func newSharedStore(t *testing.T, byteLen uint32) (uint32, func()) {
	t.Helper()
	h, _ := sabAlloc(byteLen, byteLen, false)
	return h, func() { sabRelease(h) }
}

// runAgent runs v and fails the test on an engine error. Safe to call from a goroutine.
func runAgent(t *testing.T, v *VM, what string) value.Value {
	t.Helper()
	res, err := v.Run()
	if err != nil {
		t.Errorf("%s: run: %v", what, err)
	}
	return res
}

// globalString reads a global out of a VM and renders it as a string.
func globalString(t *testing.T, v *VM, name string) string {
	t.Helper()
	got, err := v.GetProperty(value.NewObject(v.globalObj), name)
	if err != nil {
		t.Fatalf("read global %s: %v", name, err)
	}
	return v.ToString(got)
}

// runString runs src in a fresh agent and returns its result as a string (rendered by the SAME VM —
// a value is an arena-relative ref and means nothing anywhere else).
func runString(t *testing.T, src string) string {
	t.Helper()
	v := newAgent(t, src)
	defer v.Close()
	return v.ToString(runAgent(t, v, "run"))
}

// TestAtomicsSharedRMWLosesNoUpdate: two agents each add 1 to the same element N times, per element width and, for sub-word widths (CAS loop), at several byte offsets in the word.
// N keeps the total inside the element's range so the expectation is exact.
//
// ABLATION: replace atomicRef.update's shared arms with load/f/store (no CAS) and this fails within
// a run or two on every width; drop the `&^ 3` from the sub-word arm and the two agents serialize on
// different words, which fails it too.
func TestAtomicsSharedRMWLosesNoUpdate(t *testing.T) {
	cases := []struct {
		ctor  string
		index int
		iters int // per agent; 2×iters must fit the element
	}{
		{"Uint32Array", 0, 4000},
		{"Int32Array", 1, 4000},
		{"BigUint64Array", 0, 4000},
		{"Uint16Array", 3, 4000}, // byte offset 6: the high half of a word
		{"Uint16Array", 2, 4000}, // byte offset 4: the low half of the second word
		{"Uint8Array", 5, 120},   // byte offset 5: shift 8 within its word
		{"Uint8Array", 0, 120},   // byte offset 0: shift 0
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%s[%d]", c.ctor, c.index), func(t *testing.T) {
			h, release := newSharedStore(t, 64)
			defer release()
			one := "1"
			if strings.HasPrefix(c.ctor, "Big") {
				one = "1n"
			}
			src := fmt.Sprintf("var a=new %s(sab); for (var i=0;i<%d;i++) Atomics.add(a,%d,%s); 0",
				c.ctor, c.iters, c.index, one)
			var vms [2]*VM
			for i := range vms {
				vms[i] = newAgent(t, src)
				defer vms[i].Close()
				shareInto(t, vms[i], h, "sab")
			}
			var wg sync.WaitGroup
			for i := range vms {
				wg.Add(1)
				go func(v *VM) { defer wg.Done(); runAgent(t, v, "adder") }(vms[i])
			}
			wg.Wait()

			// Read the total back through a THIRD agent, together with the byte-wise sum of the whole
			// 64-byte buffer: for a correct run that sum is just the little-endian byte sum of the one
			// element that changed, so a sub-word update that wrote past its field shows up here.
			reader := newAgent(t, fmt.Sprintf(`var a=new %s(sab); var b=new Uint8Array(sab);
				var other=0; for (var i=0;i<64;i++) other+=b[i];
				"" + a[%d] + ":" + other`, c.ctor, c.index))
			defer reader.Close()
			shareInto(t, reader, h, "sab")
			total := 2 * c.iters
			want := fmt.Sprintf("%d:%d", total, byteSum(uint64(total)))
			if got := reader.ToString(runAgent(t, reader, "reader")); got != want {
				t.Fatalf("%s[%d] = %s, want %s (element:whole-buffer-byte-sum) — updates were lost or a "+
					"neighbouring element was damaged", c.ctor, c.index, got, want)
			}
		})
	}
}

// byteSum is the sum of the little-endian bytes of n — what a Uint8Array walk of the whole buffer must
// come to when n is the only non-zero element.
func byteSum(n uint64) int {
	s := 0
	for ; n != 0; n >>= 8 {
		s += int(n & 0xff)
	}
	return s
}

// TestAtomicsSubWordNeighbourIsolation: eight agents each exchange their own tag into their own byte of two words; the final state is exact however they interleave, so it asserts a sub-word atomic touched nothing but its field.
//
// ABLATION: drop the `& mask` from the sub-word CAS arm and neighbours are clobbered at once; use
// `r.off & 7` as the shift (a uint64-word assumption) and bytes 4..7 land on the wrong field.
func TestAtomicsSubWordNeighbourIsolation(t *testing.T) {
	const iters = 20000
	h, release := newSharedStore(t, 8)
	defer release()
	var vms [8]*VM
	for i := range vms {
		vms[i] = newAgent(t, fmt.Sprintf(
			"var a=new Uint8Array(sab); for (var j=0;j<%d;j++) Atomics.exchange(a,%d,%d); 0", iters, i, i+1))
		defer vms[i].Close()
		shareInto(t, vms[i], h, "sab")
	}
	var wg sync.WaitGroup
	for i := range vms {
		wg.Add(1)
		go func(v *VM) { defer wg.Done(); runAgent(t, v, "byte tagger") }(vms[i])
	}
	wg.Wait()

	reader := newAgent(t, `var a=new Uint8Array(sab); var s=""; for (var i=0;i<8;i++) s += a[i] + ","; s`)
	defer reader.Close()
	shareInto(t, reader, h, "sab")
	if got := reader.ToString(runAgent(t, reader, "reader")); got != "1,2,3,4,5,6,7,8," {
		t.Fatalf("bytes = %s, want 1,2,3,4,5,6,7,8, — a sub-word atomic wrote outside its field", got)
	}
}

// TestAtomicsSharedLoadStoreRace drives Atomics.store and Atomics.load of one element from two agents; it asserts no interleaving and exists for the race detector.
//
// ABLATION: point hostAtomicsLoad back at typedArrayGet and -race reports a data race immediately.
func TestAtomicsSharedLoadStoreRace(t *testing.T) {
	h, release := newSharedStore(t, 16)
	defer release()
	writer := newAgent(t, `var a=new Int32Array(sab); for (var i=0;i<20000;i++) Atomics.store(a,1,i); 0`)
	defer writer.Close()
	shareInto(t, writer, h, "sab")
	reader := newAgent(t, `var a=new Int32Array(sab); var n=0; for (var i=0;i<20000;i++) n+=Atomics.load(a,1); n>=0`)
	defer reader.Close()
	shareInto(t, reader, h, "sab")
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); runAgent(t, writer, "writer") }()
	go func() { defer wg.Done(); runAgent(t, reader, "reader") }()
	wg.Wait()
}

// TestAtomicsSubWordMatchesPlainBuffer pins the shift/mask arithmetic against the plain path: the same program over a SharedArrayBuffer and an ArrayBuffer, every byte offset, kind and operation, single agent.
func TestAtomicsSubWordMatchesPlainBuffer(t *testing.T) {
	body := `var out="";
		for (var i=0;i<%[2]d;i++) {
			var a=new %[1]s(BUF);
			a[i]=%[3]s;
			out += Atomics.add(a,i,7%[4]s) + "/" + a[i] + "|";
			out += Atomics.and(a,i,0x5A%[4]s) + "/" + a[i] + "|";
			out += Atomics.or(a,i,0xA5%[4]s) + "/" + a[i] + "|";
			out += Atomics.xor(a,i,0xFF%[4]s) + "/" + a[i] + "|";
			out += Atomics.sub(a,i,9%[4]s) + "/" + a[i] + "|";
			out += Atomics.exchange(a,i,3%[4]s) + "/" + a[i] + "|";
			out += Atomics.compareExchange(a,i,3%[4]s,9%[4]s) + "/" + a[i] + "|";
			out += Atomics.compareExchange(a,i,4%[4]s,1%[4]s) + "/" + a[i] + "|";
			out += Atomics.store(a,i,%[3]s) + "/" + Atomics.load(a,i) + "|";
			var b=new Uint8Array(a.buffer); var w=""; for (var k=0;k<16;k++) w+=b[k]+",";
			out += w + ";";
		}
		out`
	for _, c := range []struct {
		ctor string
		n    int
		seed string
	}{
		{"Int8Array", 16, "-3"},
		{"Uint8Array", 16, "200"},
		{"Int16Array", 8, "-300"},
		{"Uint16Array", 8, "40000"},
		{"Int32Array", 4, "-70000"},
		{"Uint32Array", 4, "3000000000"},
		{"BigInt64Array", 2, "-5n"},
		{"BigUint64Array", 2, "18446744073709551000n"},
	} {
		t.Run(c.ctor, func(t *testing.T) {
			suffix := "" // a BigInt array takes BigInt operands and throws on a Number
			if strings.HasPrefix(c.ctor, "Big") {
				suffix = "n"
			}
			src := fmt.Sprintf(body, c.ctor, c.n, c.seed, suffix)
			shared := runString(t, strings.ReplaceAll(src, "BUF", "new SharedArrayBuffer(16)"))
			plain := runString(t, strings.ReplaceAll(src, "BUF", "new ArrayBuffer(16)"))
			if shared != plain {
				t.Fatalf("%s: shared and non-shared disagree\n shared = %s\n plain  = %s", c.ctor, shared, plain)
			}
			if shared == "" || shared == "undefined" {
				t.Fatalf("%s: result is %q — the probe measured nothing", c.ctor, shared)
			}
		})
	}
}
