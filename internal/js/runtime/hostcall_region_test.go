package runtime

import (
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestHostCallArgsInPlace calls host functions whose arguments are the caller's operand region: every
// argument count reads its own values, a host call nested in JS a host function runs reads its own
// region, and a host function that lets the collector run while it calls JS still reads the fresh
// strings and objects only the region holds. The arguments lie in the arena, not in a copy.
func TestHostCallArgsInPlace(t *testing.T) {
	src := `
		function mk(i) { return "s" + i; }
		function churn() { var n = 0, o; for (var i = 0; i < 10000; i++) { o = { k: "x" + i }; n++; } return sig(n, "in"); }
		var out = [sig(), sig(1), sig(1, "b"), sig(1, "b", true, null, undefined, 2.5)];
		for (var t = 0; t < 20; t++) out.push(around(mk(t), churn, mk(t + 1), { v: t }));
		out.join(",")`
	var want []string
	want = append(want, "", "1", "1|b", "1|b|true|null|undefined|2.5")
	for i := range 20 {
		want = append(want, "s"+strconv.Itoa(i)+"|10000|in|s"+strconv.Itoa(i+1)+"|"+strconv.Itoa(i))
	}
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
			join := func(vm *VM, args []value.Value) (value.Value, error) {
				parts := make([]string, len(args))
				for i, a := range args {
					parts[i] = vm.ToString(a)
				}
				return vm.AllocString(strings.Join(parts, "|"))
			}
			copied := 0
			sig, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
				if len(args) > 0 && !inArena(vm, args) {
					copied++
				}
				return join(vm, args)
			})
			if err != nil {
				t.Fatal(err)
			}
			around, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
				vm.LeaveHostCall()
				inner, err := vm.Call(args[1], value.Undefined, nil)
				vm.ReenterHostCall()
				if err != nil {
					return value.Undefined, err
				}
				o, err := vm.GetProperty(args[3], "v")
				if err != nil {
					return value.Undefined, err
				}
				return join(vm, []value.Value{args[0], inner, args[2], o})
			})
			if err != nil {
				t.Fatal(err)
			}
			for name, f := range map[string]value.Value{"sig": sig, "around": around} {
				if err := v.DefineGlobal(name, f); err != nil {
					t.Fatal(err)
				}
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if s := v.ToString(got); s != strings.Join(want, ",") {
				t.Fatalf("got %q\nwant %q", s, strings.Join(want, ","))
			}
			if copied != 0 {
				t.Fatalf("%d host calls read a copy of their arguments", copied)
			}
		})
	}
}

// inArena reports whether args lie in vm's arena, as the caller's operand region does.
func inArena(vm *VM, args []value.Value) bool {
	b := vm.mem.Bytes()
	p, lo := uintptr(unsafe.Pointer(&args[0])), uintptr(unsafe.Pointer(&b[0]))
	return p >= lo && p < lo+uintptr(len(b))
}
