package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Every NaN the lowered tiers produce must be bit-identical to the bytecode tier's.
//
// The bytecode tier boxes through value.Number, which folds ANY NaN to canonicalNaN
// (0x7FF8000000000000). A lowered tier keeps raw f64 in a register, so it can hand out a different
// SIGN (x86's default QNaN 0xFFF8… from Inf-Inf, 0*Inf, 0/0) or PAYLOAD (Go's math.NaN()
// 0x7FF8000000000001 from SvcToNumber/SvcStringToNumber). SameValue is raw Value equality
// (object.go), so a non-canonical NaN makes Object.is(NaN, NaN) false.
//
// capture() is a HOST function recording its argument's RAW Value, so no return-path
// canonicalization (boxNativeRet) masks a divergence.
func TestNaNCanonicalTierAgreement(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"plus_undefined_direct", `(function(){ var f = function(){ return +undefined }; var r = 0; for (var i = 0; i < 80; i = i + 1) { r = f() } capture(r) })()`},
		{"plus_undefined_once", `capture(+undefined)`},
		{"zero_div_zero", `(function(){ var f = function(){ return 0/0 }; var r = 0; for (var i = 0; i < 80; i = i + 1) { r = f() } capture(r) })()`},
		{"inf_minus_inf", `(function(){ var f = function(){ var a = 1/0; return a - a }; var r = 0; for (var i = 0; i < 80; i = i + 1) { r = f() } capture(r) })()`},
		{"zero_times_inf", `(function(){ var f = function(){ var a = 1/0; return a * 0 }; var r = 0; for (var i = 0; i < 80; i = i + 1) { r = f() } capture(r) })()`},
		// SSE propagates a NaN operand's payload, so canonNaNSign cannot fold this; canonNaNIf can.
		{"obj_to_number_mul", `(function(){ var o = {}; var f = function(x){ return x * 2 }; var r = 0; for (var i = 0; i < 80; i = i + 1) { r = f(o) } capture(r) })()`},
		{"obj_to_number_add", `(function(){ var o = {}; var f = function(x){ return x - 1 }; var r = 0; for (var i = 0; i < 80; i = i + 1) { r = f(o) } capture(r) })()`},
		{"badstring_to_number", `(function(){ var s = "zz"; var f = function(x){ return x * 2 }; var r = 0; for (var i = 0; i < 80; i = i + 1) { r = f(s) } capture(r) })()`},
		// Unary + hands its ToNumber result straight to a register: object, static string, dynamic string.
		{"plus_object", `(function(){ var o = {}; var r = 0; for (var i = 0; i < 80; i = i + 1) { r = +o } capture(r) })()`},
		{"plus_badstring_static", `(function(){ var r = 0; for (var i = 0; i < 80; i = i + 1) { r = +"zz" } capture(r) })()`},
		{"plus_badstring_dynamic", `(function(){ var a = ["zz", "yy"]; var r = 0; for (var i = 0; i < 80; i = i + 1) { r = +a[i & 1] } capture(r) })()`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				var got value.Value
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.InstallBuiltins(); err != nil {
					t.Fatal(err)
				}
				host, err := v.DefineHostFunc(func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
					if len(args) > 0 {
						got = args[0]
					}
					return value.Undefined, nil
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := v.DefineGlobal("capture", host); err != nil {
					t.Fatal(err)
				}
				if err := v.LoadProgram(p); err != nil {
					t.Fatal(err)
				}
				if _, err := v.Run(); err != nil {
					t.Fatal(err)
				}
				return got
			}
			bc, nat := run(), run(WithNative())
			t.Logf("bytecode=0x%016x native=0x%016x", bc.Payload, nat.Payload)
			if bc != nat {
				t.Errorf("DIVERGENCE bytecode=0x%016x native=0x%016x", bc.Payload, nat.Payload)
			}
		})
	}
}
