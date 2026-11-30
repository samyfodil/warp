package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestWithToObject(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"with number primitive falls through", `var o=2; var foo=1; with(o){ foo=42 } foo`, 42},
		{"with object prop", `var x=0; with({x:7}){ x=x+1 } x`, 0}, // x resolves to with-obj, outer x untouched
		{"with null throws", `var r=0; try { with(null){} } catch(e){ r = e instanceof TypeError?1:2 } r`, 1},
		{"with undefined throws", `var r=0; try { with(undefined){} } catch(e){ r = e instanceof TypeError?1:2 } r`, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, c.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if !got.IsNumber() || got.Number() != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// TestWithDelete: `delete name` inside a `with` removes the property from the with-object when the
// name resolves there, and is true for an unresolved name (sloppy).
func TestWithDelete(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"delete with-object prop", `var o={p:1,q:2}; with(o){ delete p } o.hasOwnProperty("p")?1:0`, 0},
		{"sibling prop survives", `var o={p:1,q:2}; with(o){ delete p } o.q`, 2},
		{"delete result true", `var o={p:1}; var r; with(o){ r=delete p } r?1:0`, 1},
		{"delete unresolved name true", `var o={}; var r; with(o){ r=delete zzz } r?1:0`, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, c.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if !got.IsNumber() || got.Number() != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// TestWithReferenceOnce: a compound assignment inside `with` resolves its target reference ONCE.
// In `with(scope){ x -= 1 }` where scope's `x` getter does `delete this.x`, the write must still hit
// scope (recreating x = 1), not fall through to the global — even though `x` is gone by write time.
// (test262 S11.13.2_A5.* / object-environment-record SetMutableBinding.)
func TestWithReferenceOnce(t *testing.T) {
	getterDelX := `var x=0; var scope={get x(){ delete this.x; return 2; }};`
	cases := []struct {
		name, src string
		want      float64
	}{
		{"compound write recreates on with-object", getterDelX + `with(scope){ x -= 1 } scope.x`, 1},
		{"global binding untouched", getterDelX + `with(scope){ x -= 1 } x`, 0},
		{"plus-equals same base", getterDelX + `with(scope){ x += 10 } scope.x`, 12},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, c.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if !got.IsNumber() || got.Number() != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
