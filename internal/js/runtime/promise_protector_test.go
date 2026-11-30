package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestPromiseProtector: mem.HdrPromiseProto names the realm's %Promise.prototype% until its constructor
// is written, its @@species is redefined or the constructor is deleted, each of which trips it for
// good; a promise hook withholds it only while installed.
func TestPromiseProtector(t *testing.T) {
	for _, c := range []struct {
		name, src string
		armed     bool
	}{
		{"pristine", `Promise.resolve(1).then(x => x)`, true},
		{"instance property", `var p = Promise.resolve(1); p.constructor = Object; p.then(x => x)`, true},
		{"constructor written", `Promise.prototype.constructor = Object`, false},
		{"constructor same value", `Promise.prototype.constructor = Promise`, false},
		{"species redefined", `Object.defineProperty(Promise, Symbol.species, {get() { return Promise; }})`, false},
		{"constructor deleted", `delete Promise.prototype.constructor`, false},
		{"constructor accessor", `Object.defineProperty(Promise.prototype, "constructor", {get() { return Promise; }})`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := New(mem.New(1<<24, 1<<18))
			if err := v.LoadProgram(compileProgram(t, c.src)); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			if got := v.mem.ReadUint32(mem.HdrPromiseProto); got != v.promiseProto || got == 0 {
				t.Fatalf("before the run: %d, want %%Promise.prototype%% %d", got, v.promiseProto)
			}
			if _, err := v.Run(); err != nil {
				t.Fatal(err)
			}
			if armed := v.mem.ReadUint32(mem.HdrPromiseProto) == v.promiseProto; armed != c.armed {
				t.Fatalf("armed %v, want %v", armed, c.armed)
			}
		})
	}
	t.Run("hooks", func(t *testing.T) {
		v := New(mem.New(1<<24, 1<<18))
		if err := v.LoadProgram(compileProgram(t, `function hook() {}`)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		hook, err := v.getMember(v.GlobalThis().Ref(), "hook")
		if err != nil {
			t.Fatal(err)
		}
		v.SetPromiseHooks(hook, value.Undefined, value.Undefined, value.Undefined)
		if got := v.mem.ReadUint32(mem.HdrPromiseProto); got != 0 {
			t.Fatalf("with a hook: %d, want 0", got)
		}
		v.SetPromiseHooks(value.Undefined, value.Undefined, value.Undefined, value.Undefined)
		if got := v.mem.ReadUint32(mem.HdrPromiseProto); got != v.promiseProto {
			t.Fatalf("hooks removed: %d, want %d", got, v.promiseProto)
		}
	})
}
