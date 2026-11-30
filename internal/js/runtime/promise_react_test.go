package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestPromiseReactKeepsItsArguments: a ReactBound reaction holds its bound arguments while its promise
// is pending, through a collection and the allocations after it, and hands them to the handler before
// the settled value.
func TestPromiseReactKeepsItsArguments(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18))
	if err := v.LoadProgram(compileProgram(t, `0`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	got := ""
	rec, err := v.DefineHostFunc(func(vv *VM, _ value.Value, args []value.Value) (value.Value, error) {
		for _, a := range args {
			if a.IsObjectLike() {
				k, err := vv.getMember(a.Ref(), "k")
				if err != nil {
					return value.Undefined, err
				}
				a = k
			}
			got += vv.ToString(a) + ";"
		}
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := v.NewPendingPromise()
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("p", p); err != nil {
		t.Fatal(err)
	}
	o, err := v.newObject()
	if err != nil {
		t.Fatal(err)
	}
	if err := v.setMember(o.Ref(), "k", value.Number(7)); err != nil {
		t.Fatal(err)
	}
	s, err := v.AllocString("str")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := v.PromiseReact(p, rec, value.Undefined, []value.Value{o, s}); !ok || err != nil {
		t.Fatalf("PromiseReact = %v, %v", ok, err)
	}
	v.collect()
	for range 2000 {
		x, err := v.newObject()
		if err != nil {
			t.Fatal(err)
		}
		if err := v.setMember(x.Ref(), "k", value.Number(-1)); err != nil {
			t.Fatal(err)
		}
		if _, err := v.AllocString("churn"); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := v.SettlePromise(p, value.Number(1), false); !ok || err != nil {
		t.Fatalf("SettlePromise = %v, %v", ok, err)
	}
	if err := v.RunJobs(); err != nil {
		t.Fatal(err)
	}
	if got != "7;str;1;" {
		t.Fatalf("handler saw %q, want 7;str;1;", got)
	}
}
