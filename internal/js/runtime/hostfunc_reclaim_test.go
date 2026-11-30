package runtime

import (
	"slices"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestHostFuncTableBounded makes a host function per call: the collector frees the entries of the
// functions it sweeps, so the host table stays bounded, and a function made on a reused entry runs its
// own Go function while the ones kept alive still run theirs.
func TestHostFuncTableBounded(t *testing.T) {
	const n = 60000
	src := `
		var kept = [], bad = 0;
		for (var i = 0; i < 60000; i++) {
			var f = make(i);
			if (f(1) !== i + 1) bad++;
			if (i % 1000 === 0) kept.push(f);
		}
		for (var j = 0; j < kept.length; j++) if (kept[j](2) !== j * 1000 + 2) bad++;
		bad`
	p := compileProgram(t, src)
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
		t.Run(tier.name, func(t *testing.T) {
			v := New(mem.New(1<<22, 1<<16), tier.opts...)
			if err := v.LoadProgram(p); err != nil {
				t.Fatalf("LoadProgram: %v", err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			base := v.HostFuncCount()
			mk, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
				k := args[0].Number()
				return vm.DefineHostFunc(func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
					return value.Number(k + args[0].Number()), nil
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := v.DefineGlobal("make", mk); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			wantNumber(t, src, got, 0)
			if grown := v.HostFuncCount() - base; grown > n/4 {
				t.Fatalf("host table grew by %d entries for %d functions made", grown, n)
			}
			if live := len(v.hostFuncs) - len(v.hostFree) - base; live > n/4 {
				t.Fatalf("%d host entries live", live)
			}
		})
	}
}

// TestRecordedHostIDsAreKept: the tables that recognize a builtin by its host id (every realm's
// RegExp.prototype.exec, Object.prototype.toString and Error.prototype.toString) keep the id's entry
// for good. Once a realm drops those functions and the collector sweeps them, the functions made later
// never take their ids, so none is mistaken for the builtin.
func TestRecordedHostIDsAreKept(t *testing.T) {
	v := New(mem.New(16<<20, 1<<17))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	g, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	recorded := []uint32{v.reExecHosts[len(v.reExecHosts)-1], v.objToStringHosts[len(v.objToStringHosts)-1],
		v.errToStringHosts[len(v.errToStringHosts)-1]}
	if _, err := v.EvalInRealm(g.Ref(), `delete RegExp.prototype.exec; delete Object.prototype.toString; delete Error.prototype.toString; 0`); err != nil {
		t.Fatal(err)
	}
	v.mem.SetGCStress(true)
	if _, err := v.EvalScript(hostCapChurn); err != nil {
		t.Fatal(err)
	}
	v.mem.SetGCStress(false)
	for range len(v.hostFree) + 1 {
		f, err := v.DefineHostFunc(hostNoop)
		if err != nil {
			t.Fatal(err)
		}
		if id := v.readU32(v.objInternal(f.Ref()), value.FuncTargetOff); slices.Contains(recorded, id) {
			t.Fatalf("a new host function took the recorded id %d", id)
		}
	}
}
