package util_test

import (
	"bytes"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/process"
	"github.com/samyfodil/warp/nodejs/require"
	. "github.com/samyfodil/warp/nodejs/util"
)

func TestUtil_Format(t *testing.T) {
	vm := newVM(t)
	util, err := New(vm)
	if err != nil {
		t.Fatal(err)
	}

	var b bytes.Buffer
	if err := util.Format(&b, "Test: %% %д %s %d, %j", values(t, vm, "string", 42, map[string]any{})...); err != nil {
		t.Fatal(err)
	}

	if res := b.String(); res != "Test: % %д string 42, {}" {
		t.Fatalf("Unexpected result: '%s'", res)
	}
}

func TestUtil_Format_NoArgs(t *testing.T) {
	vm := newVM(t)
	util, err := New(vm)
	if err != nil {
		t.Fatal(err)
	}

	var b bytes.Buffer
	if err := util.Format(&b, "Test: %s %d, %j"); err != nil {
		t.Fatal(err)
	}

	if res := b.String(); res != "Test: %s %d, %j" {
		t.Fatalf("Unexpected result: '%s'", res)
	}
}

func TestUtil_Format_LessArgs(t *testing.T) {
	vm := newVM(t)
	util, err := New(vm)
	if err != nil {
		t.Fatal(err)
	}

	var b bytes.Buffer
	if err := util.Format(&b, "Test: %s %d, %j", values(t, vm, "string", 42)...); err != nil {
		t.Fatal(err)
	}

	if res := b.String(); res != "Test: string 42, %j" {
		t.Fatalf("Unexpected result: '%s'", res)
	}
}

func TestUtil_Format_MoreArgs(t *testing.T) {
	vm := newVM(t)
	util, err := New(vm)
	if err != nil {
		t.Fatal(err)
	}

	var b bytes.Buffer
	if err := util.Format(&b, "Test: %s %d, %j", values(t, vm, "string", 42, map[string]any{}, 42.42)...); err != nil {
		t.Fatal(err)
	}

	if res := b.String(); res != "Test: string 42, {} 42.42" {
		t.Fatalf("Unexpected result: '%s'", res)
	}
}

func TestJSNoArgs(t *testing.T) {
	vm := newVM(t)

	util, err := require.Require(vm, ModuleName)
	if err != nil {
		t.Fatal(err)
	}
	if util.IsObject() {
		format, err := util.Get("format")
		if err != nil {
			t.Fatal(err)
		}
		if format.IsFunction() {
			res, err := format.Call(util)
			if err != nil {
				t.Fatal(err)
			}
			if v := res.Export(); v != "" {
				t.Fatalf("Unexpected result: %v", v)
			}
		}
	}
}

func values(t *testing.T, vm *js.Runtime, xs ...any) []js.Value {
	t.Helper()
	out := make([]js.Value, len(xs))
	for i, x := range xs {
		v, err := vm.ToValue(x)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = v
	}
	return out
}

func newVM(t *testing.T) *js.Runtime {
	t.Helper()
	vm, err := js.New(js.WithHost(hostos.Real()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vm.Close)
	// util.inspect is node's lib, which runs with require and process, as it does in node.
	if _, err := new(require.Registry).Enable(vm); err != nil {
		t.Fatal(err)
	}
	if err := process.Enable(vm); err != nil {
		t.Fatal(err)
	}
	return vm
}
