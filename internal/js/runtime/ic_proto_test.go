package runtime

// Tests for the per-name IC's PROTO words (icProbeProto/icScanProto): a complete own-miss served
// from the receiver's immediate prototype's cached direct-block slot. Every case first WARMS the
// cache (a read through one shape) and then mutates shape/proto/entry and re-reads through the
// same name-const, so the probe path — not just the cold full path — is what's under test. The
// const pool dedups name text, so every `.m` in one program shares one IC entry.

import "testing"

func TestRunICProtoSlot(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Warm proto hit: same site reads an inherited data prop many times.
		{"proto data hit warm", `
			var proto = { m: 7 };
			var s = 0;
			for (var i = 0; i < 10; i++) { s += Object.create(proto).m; }
			s`, 70},
		// Class-method dispatch (the motivating shape): method value read off the prototype.
		{"class method dispatch", `
			class C { m() { return 5; } }
			var o = new C(), s = 0;
			for (var i = 0; i < 10; i++) { s += o.m(); }
			s`, 50},
		// Own data prop added AFTER the proto slot is cached: own must win (own scan runs first).
		{"own data shadows cached proto", `
			var proto = { m: 1 };
			var o = Object.create(proto);
			var a = o.m;         // warms the proto slot
			o.m = 2;             // own shadow
			a * 10 + o.m`, 12},
		// THE adversarial repro: own ACCESSOR named m on a receiver whose direct block misses the
		// word0 guard (slot 0 is x) — the proto probe must be suppressed and the getter must run.
		{"own accessor shadows cached proto", `
			var proto = { m: 41 };
			var w = Object.create(proto).m;  // warms: proto slot cached
			var evil = Object.create(proto);
			evil.x = 1;                       // slot 0 = x, so the ownIdx guard misses
			Object.defineProperty(evil, "m", { get: function () { return 9; } });
			w + evil.m`, 50},
		// Proto method redefined IN PLACE: the cached slot's box holds the new value.
		{"proto redefine in place", `
			var proto = { m: 3 };
			var o = Object.create(proto);
			var a = o.m;          // warm
			proto.m = 4;          // in-place overwrite
			a * 10 + o.m`, 34},
		// Proto entry converted to an ACCESSOR at the same slot: flags recheck rejects, getter runs
		// with the RIGHT receiver.
		{"proto data becomes accessor", `
			var proto = { m: 1 };
			var o = Object.create(proto);
			o.tag = 6;
			var a = o.m;          // warm the proto slot
			Object.defineProperty(proto, "m", { get: function () { return this.tag; } });
			a * 10 + o.m`, 16},
		// delete on a small proto: the shift renumbers/zeroes the cached slot → clean miss →
		// resolution continues up the chain (grand-proto), matching the full walk.
		{"delete proto method small", `
			var grand = { m: 8 };
			var proto = Object.create(grand); proto.m = 2;
			var o = Object.create(proto);
			var a = o.m;          // warm: caches proto's own m
			delete proto.m;
			a * 10 + o.m`, 28},
		// setPrototypeOf swap: the token identity check misses, then recaches on the new proto.
		{"setPrototypeOf swap", `
			var p1 = { m: 1 }, p2 = { m: 2 };
			var o = Object.create(p1);
			var a = o.m;          // warm on p1
			Object.setPrototypeOf(o, p2);
			var b = o.m;          // must re-resolve on p2 (and recache)
			var c = o.m;          // warm hit on p2
			a * 100 + b * 10 + c`, 122},
		// Receiver with > DirectProps own props (extension chain): the count gate must keep the
		// proto probe off; the own prop (in the extension chain) must still win over the proto's.
		{"big receiver extension chain own wins", `
			var proto = { m: 1 };
			var w = Object.create(proto).m;   // warm the proto slot
			var big = Object.create(proto);
			big.a=1; big.b=1; big.c=1; big.d=1; big.e=1; big.f=1; big.g=1; big.h=1; // 8 fill the direct block
			big.m = 5;                         // 9th: lands in the extension chain
			w * 10 + big.m`, 15},
		// Exotic proto (an array): objInternal != 0 → never probed/cached; length resolves
		// exotically through the chain.
		{"array as proto exotic precedence", `
			var arr = [1, 2, 3];
			var o = Object.create(arr);
			var a = o.length;     // exotic own value through the proto chain
			var b = o.length;     // repeat: must not have been mis-cached
			a * 10 + b`, 33},
		// Depth-2 hit (grand-proto): never cached, but repeatedly correct.
		{"grand proto stays correct", `
			var grand = { m: 4 };
			var proto = Object.create(grand);
			var o = Object.create(proto);
			o.m + o.m + o.m`, 12},
		// Polymorphic protos through ONE site: alternating receivers keep re-validating cleanly.
		{"polymorphic protos", `
			var p1 = { m: 1 }, p2 = { m: 2 };
			var a = Object.create(p1), b = Object.create(p2), s = 0;
			for (var i = 0; i < 4; i++) { s += a.m + b.m; }
			s`, 12},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runClass(t, tc.src)
			if !got.IsNumber() || got.Number() != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
