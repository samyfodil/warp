package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// TestFuncIDInFlags checks that a JavaScript function object's flags name its FuncCell's flat id,
// whether the machine code (handMakeFunc, with and without upvalues) or Go (vm.newFunction, the
// interpreter's births) made it, and that calls through handCall, handCallJS and the getter call
// give the answers the functions do.
func TestFuncIDInFlags(t *testing.T) {
	for _, opts := range [][]Option{{WithNative()}, nil} {
		testFuncIDInFlags(t, opts)
	}
}

func testFuncIDInFlags(t *testing.T, opts []Option) {
	src := `function decl(x) { return x + 1; }
	var o = { get g() { return 3; } };
	globalThis.decl = decl;
	globalThis.make = function () { return function (x) { return x + 2; }; };
	globalThis.made = make();
	globalThis.arrows = [];
	for (let i = 0; i < 4; i++) arrows.push((x) => x + i);
	globalThis.run = function () {
		var s = 0;
		for (var i = 0; i < 100; i++) s += decl(i) + make()(i) + arrows[i % 4](i) + decl.call(null, i) + o.g;
		return s;
	};`
	ast, err := parser.Parse("funcid.js", src)
	if err != nil {
		t.Fatal(err)
	}
	p, err := compiler.Compile(ast)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(1<<26, 1<<18), opts...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	global := v.GlobalThis().Ref()
	fns := []string{"decl", "make", "made", "run"}
	arrows, err := v.getMember(global, "arrows")
	if err != nil {
		t.Fatal(err)
	}
	var check []value.Value
	for _, name := range fns {
		f, err := v.getMember(global, name)
		if err != nil {
			t.Fatal(err)
		}
		check = append(check, f)
	}
	for i := range 4 {
		f, err := v.getMember(arrows.Ref(), string(rune('0'+i)))
		if err != nil {
			t.Fatal(err)
		}
		check = append(check, f)
	}
	for i, f := range check {
		if f.Kind != value.KindFunction {
			t.Fatalf("function %d: kind %v", i, f.Kind)
		}
		target := v.readU32(v.objInternal(f.Ref()), value.FuncTargetOff)
		if id := v.readU32(f.Ref(), value.ObjFlagsOff) >> value.ObjFuncIDShift; id != target+1 {
			t.Errorf("function %d: flags id %d, want %d", i, id, target+1)
		}
	}
	run := check[3]
	got, err := v.Call(run, value.Undefined, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := 0.0
	for i := range 100 {
		x := float64(i)
		want += (x + 1) + (x + 2) + (x + float64(i%4)) + (x + 1) + 3
	}
	if got.Number() != want {
		t.Fatalf("run() = %v, want %v", got.Number(), want)
	}
}
