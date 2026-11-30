package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestRunBoxedPrimitive checks boxed primitives: a constructor that wraps its argument (via
// SetPrimitive) produces an object that is typeof "object" and truthy, yet unwraps to its
// primitive under coercion — `+`, relational, `==`, and numeric operators.
func TestRunBoxedPrimitive(t *testing.T) {
	// new Box(x) boxes x; Box(x) returns x, the dual shape of Number/Boolean/String. Like the real wrappers it exposes its primitive through an own valueOf, so ToPrimitive unwraps it.
	box := func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		arg := value.Undefined
		if len(args) > 0 {
			arg = args[0]
		}
		if this.IsObjectLike() {
			if err := vm.SetPrimitive(this, arg); err != nil {
				return value.Undefined, err
			}
			valueOf, err := vm.DefineHostFunc(func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
				p, _ := vm.boxedPrimitive(this.Ref())
				return p, nil
			})
			if err != nil {
				return value.Undefined, err
			}
			return value.Undefined, vm.SetProperty(this, "valueOf", valueOf)
		}
		return arg, nil
	}
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"boxed number adds", "new Box(5) + 1", 6},
		{"two boxed numbers multiply", "new Box(2) * new Box(3)", 6},
		{"two boxed booleans add", "new Box(true) + new Box(true)", 2},
		{"boxed string coerces numerically", `new Box("10") - new Box("3")`, 7},
		{"boxed number relational", "var r = 0; if (new Box(5) > new Box(3)) { r = 1; } r", 1},
		{"boxed number == primitive", "var r = 0; if (new Box(7) == 7) { r = 1; } r", 1},
		{"boxed primitive is typeof object", `var r = 0; if (typeof new Box(5) === "object") { r = 1; } r`, 1},
		{"boxed false is truthy (an object)", "var r = 0; if (new Box(false)) { r = 1; } r", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			hostGlobal(t, v, "Box", box)
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}

// TestToPrimitive covers ordinary ToPrimitive (valueOf/toString in hint order) and @@toPrimitive
// across the coercion sites: +, arithmetic, comparison, ToNumber, ToString, computed keys.
func TestToPrimitive(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"valueOf in add", `var o={valueOf:function(){return 5;}}; o+1===6`, true},
		{"toString in string concat", `var o={toString:function(){return "x";}}; o+"!"==="x!"`, true},
		{"valueOf in subtract", `var o={valueOf:function(){return 5;}}; o-2===3`, true},
		{"valueOf in multiply", `var o={valueOf:function(){return 4;}}; o*3===12`, true},
		{"unary plus uses valueOf", `var o={valueOf:function(){return 7;}}; +o===7`, true},
		{"relational uses valueOf", `var o={valueOf:function(){return 5;}}; (o<10)&&(o>2)&&!(o>9)`, true},
		{"abstract equals object vs number", `var o={valueOf:function(){return 5;}}; o==5`, true},
		{"computed key via toString", `var k={toString:function(){return "K";}}; var o={}; o[k]=1; o.K===1`, true},
		{"@@toPrimitive number hint", `var o={}; o[Symbol.toPrimitive]=function(h){return h==="number"?9:"s";}; +o===9`, true},
		{"@@toPrimitive default hint in add", `var o={}; o[Symbol.toPrimitive]=function(h){return h==="string"?"S":1;}; o+0===1`, true},
		// String() uses the string hint (toString before valueOf). (A `${}` template desugars to `+`
		// with the default hint — a documented minor divergence.)
		{"string hint prefers toString", `var o={valueOf:function(){return 1;},toString:function(){return "T";}}; String(o)==="T"`, true},
		{"throwing valueOf propagates", `var t=false; var o={valueOf:function(){throw new TypeError("x");}}; try{o+1;}catch(e){t=e instanceof TypeError;} t`, true},
		{"both non-primitive throws", `var t=false; var o={valueOf:function(){return {};},toString:function(){return {};}}; try{o+1;}catch(e){t=e instanceof TypeError;} t`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := runClass(t, tc.src), value.Bool(tc.want); got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}
