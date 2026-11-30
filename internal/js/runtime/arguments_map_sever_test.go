package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Mapped-arguments [[ParameterMap]] alias. A sloppy, simple-parameter function's `arguments` shares one box per
// index with the parameter binding. The spec severs the alias at four points, all via Arguments
// [[DefineOwnProperty]]: delete, redefine to accessor, redefine to non-writable, and SetIntegrityLevel(frozen).
// hostObjectFreeze flips flag words raw, so it must call argDetachBox/argUnmap. Object.seal is the control that must
// not sever. These are host-code paths shared by every tier, so each case runs on all three.
func TestMappedArgumentsSevering(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// freeze severs: the later parameter write must not reach arguments[0].
		{"freeze severs", `(function(){ function f(a){ Object.freeze(arguments); a = 9; return arguments[0] } return f(1) })()`, value.Number(1)},
		{"freeze keeps current value", `(function(){ function f(a){ a = 7; Object.freeze(arguments); a = 9; return arguments[0] } return f(1) })()`, value.Number(7)},
		{"freeze severs every index", `(function(){ function f(a, b){ Object.freeze(arguments); a = 8; b = 9; return arguments[0] * 10 + arguments[1] } return f(1, 2) })()`, value.Number(12)},
		{"freeze severs the other direction", `(function(){ function f(a){ Object.freeze(arguments); return a } return f(1) })()`, value.Number(1)},
		{"freeze makes indices non-writable", `(function(){ function f(a){ Object.freeze(arguments); arguments[0] = 5; return arguments[0] } return f(1) })()`, value.Number(1)},
		{"frozen reports frozen", `(function(){ function f(a){ Object.freeze(arguments); return Object.isFrozen(arguments) ? 1 : 0 } return f(1) })()`, value.Number(1)},

		// Control: seal leaves [[Writable]] alone, so the alias survives.
		{"seal does NOT sever", `(function(){ function f(a){ Object.seal(arguments); a = 9; return arguments[0] } return f(1) })()`, value.Number(9)},
		{"sealed reports sealed", `(function(){ function f(a){ Object.seal(arguments); return Object.isSealed(arguments) ? 1 : 0 } return f(1) })()`, value.Number(1)},

		// Neighbours that were already correct, kept as anchors.
		{"delete severs", `(function(){ function f(a){ delete arguments[0]; a = 9; return arguments[0] === undefined ? 1 : 0 } return f(1) })()`, value.Number(1)},
		{"accessor redefine severs", `(function(){ function f(a){ Object.defineProperty(arguments, "0", {get: function(){ return 42 }}); a = 9; return arguments[0] } return f(1) })()`, value.Number(42)},
		{"writable:false severs", `(function(){ function f(a){ Object.defineProperty(arguments, "0", {writable: false}); a = 9; return arguments[0] } return f(1) })()`, value.Number(1)},

		{"strict is unmapped anyway", `(function(){ "use strict"; function f(a){ Object.freeze(arguments); a = 9; return arguments[0] } return f(1) })()`, value.Number(1)},
		{"default param is unmapped", `(function(){ function f(a = 0){ Object.freeze(arguments); a = 9; return arguments[0] } return f(1) })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// The construct path (`new F(...)`) must build a mapped arguments object like every other entry into a sloppy
// simple-param callee (vm.construct in super.go uses mappedArgBoxes/buildArgsObject).
func TestConstructMappedArguments(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// The write through arguments must reach the parameter binding.
		{"new: arguments write reaches param", `(function(){ function F(a){ arguments[0] = 5; this.x = a } return (new F(1)).x })()`, value.Number(5)},
		{"new: param write reaches arguments", `(function(){ function F(a){ a = 5; this.x = arguments[0] } return (new F(1)).x })()`, value.Number(5)},
		// The same source called without new is the control.
		{"call: same shape agrees", `(function(){ function F(a){ arguments[0] = 5; return a } return F(1) })()`, value.Number(5)},
		{"new: per-index mapping", `(function(){ function F(a, b){ arguments[1] = 9; this.x = a * 10 + b } return (new F(1, 2)).x })()`, value.Number(19)},
		{"new: fewer args than formals", `(function(){ function F(a, b){ b = 7; this.x = arguments.length * 10 + (arguments[1] === undefined ? 1 : 0) } return (new F(1)).x })()`, value.Number(11)},
		{"new: more args than formals", `(function(){ function F(a){ arguments[0] = 5; this.x = a * 10 + arguments[1] } return (new F(1, 3)).x })()`, value.Number(53)},
		{"new: strict stays unmapped", `(function(){ "use strict"; function F(a){ arguments[0] = 5; this.x = a } return (new F(1)).x })()`, value.Number(1)},
		{"new: arguments.length", `(function(){ function F(a){ this.x = arguments.length } return (new F(1, 2, 3)).x })()`, value.Number(3)},
		{"new: freeze severs there too", `(function(){ function F(a){ Object.freeze(arguments); a = 9; this.x = arguments[0] } return (new F(1)).x })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

// runTierCases runs each source on bytecode, emulator and native and requires all three to equal want.
func runTierCases(t *testing.T, cases []struct {
	name, src string
	want      value.Value
}) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run (%T): %v", opts, err)
				}
				return got
			}
			bc, nat := run(), run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}
