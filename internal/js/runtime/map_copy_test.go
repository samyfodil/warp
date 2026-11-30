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
