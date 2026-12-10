package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestMapFromMap: new Map(map) copies a Map's entries in order out of its table, a subclass's too,
// skipping a deleted one, when the protocol is the intrinsic one and the new Map's set is; a patched
// @@iterator (on the prototype, on a subclass's, on the instance), a patched next, or an overridden set
// on the new Map run the protocol, as the spec's iteration does.
func TestMapFromMap(t *testing.T) {
	const pre = `class S extends Map {} var m = new Map([["a", 1], ["b", 2], ["c", 3]]); m.delete("b"); m.set("d", 4);
		var s = new S(m); function show(x) { return [...x].map(e => e.join("=")).join(","); }`
	for _, c := range []struct {
		name, src, want string
		eligible        bool
	}{
		{"plain", pre + `; show(new Map(m))`, "a=1,c=3,d=4", true},
		{"subclass source", pre + `; show(new Map(s)) + "|" + show(new S(s))`, "a=1,c=3,d=4|a=1,c=3,d=4", true},
		{"prototype iterator", pre + `; Map.prototype[Symbol.iterator] = function* () { yield ["x", 9]; }; show(new Map(m))`, "x=9", false},
		{"iterator next", pre + `; Object.getPrototypeOf(new Map().entries()).next = function () { return {done: true}; }; String(new Map(m).size)`, "0", false},
		{"own iterator", pre + `; m[Symbol.iterator] = function* () { yield ["y", 8]; }; show(new Map(m))`, "y=8", false},
		{"subclass iterator", pre + `; S.prototype[Symbol.iterator] = function* () { yield ["z", 7]; }; m = s; show(new Map(s))`, "z=7", false},
		{"overridden set", pre + `; var log = []; class T extends Map { set(k, v) { log.push(k); return super.set(k, v); } }; new T(m); log.join()`, "a,c,d", true},
		// The walk past a subclass instance is the chain cache's once a copy recorded it: an @@iterator
		// the subclass's prototype gains afterwards, or loses, is still seen.
		{"subclass iterator after copies", pre + `; var r = show(new Map(s)) + "|" + show(new S(s)); S.prototype[Symbol.iterator] = function* () { yield ["z", 7]; }; m = s; r + "|" + show(new Map(s))`,
			"a=1,c=3,d=4|a=1,c=3,d=4|z=7", false},
		{"subclass iterator deleted", pre + `; show(new Map(s)); S.prototype[Symbol.iterator] = function* () { yield ["z", 7]; }; var r = show(new Map(s)); delete S.prototype[Symbol.iterator]; m = s; r + "|" + show(new Map(s))`,
			"z=7|a=1,c=3,d=4", true},
		{"deeper subclass", pre + `; class U extends S {} var u = new U(m); var r = show(new U(u)); S.prototype[Symbol.iterator] = function* () { yield ["w", 6]; }; m = u; r + "|" + show(new Map(u))`,
			"a=1,c=3,d=4|w=6", false},
		// A copy into a Map that already has entries (an adder getter set one) goes on after them.
		{"adder getter", pre + `; class W extends Map { get set() { Map.prototype.set.call(this, "pre", 0); return Map.prototype.set; } } show(new W(m))`,
			"pre=0,a=1,c=3,d=4", true},
		// More entries than a new table holds: one table of room for them, every key found again.
		{"large", pre + `; var big = new Map(); for (let i = 0; i < 9; i++) big.set("k" + i, i); big.delete("k3"); var c = new S(big); c.set("k9", 9); c.set("k0", 10);
			[...c.keys()].join() + "|" + ["k0", "k3", "k8", "k9"].map(k => c.has(k) + ":" + c.get(k)).join() + "|" + c.size`,
			"k0,k1,k2,k4,k5,k6,k7,k8,k9|true:10,false:undefined,true:8,true:9|9", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := New(mem.New(1<<24, 1<<18))
			if err := v.LoadProgram(compileProgram(t, c.src)); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatal(err)
			}
			if g := v.toString(got); g != c.want {
				t.Fatalf("got %q, want %q", g, c.want)
			}
			m, err := v.getMember(v.GlobalThis().Ref(), "m")
			if err != nil {
				t.Fatal(err)
			}
			if e := v.mapCopyEligible(m); e != c.eligible {
				t.Fatalf("mapCopyEligible = %v, want %v", e, c.eligible)
			}
		})
	}
}
