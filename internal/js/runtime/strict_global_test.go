package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// Strict-mode assignment to globals/constants, plus the non-writable built-in constants those rely on.
func TestStrictGlobalAssign(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Non-writable built-in constants: a strict assignment throws TypeError.
		{"strict undefined", `"use strict"; var r=0; try{ undefined=1 }catch(e){ r=e instanceof TypeError?1:2 } r`, 1},
		{"strict Infinity", `"use strict"; var r=0; try{ Infinity=1 }catch(e){ r=e instanceof TypeError?1:2 } r`, 1},
		{"strict Number.MAX_VALUE", `"use strict"; var r=0; try{ Number.MAX_VALUE=1 }catch(e){ r=e instanceof TypeError?1:2 } r`, 1},
		{"strict Math.PI", `"use strict"; var r=0; try{ Math.PI=1 }catch(e){ r=e instanceof TypeError?1:2 } r`, 1},
		// Unresolvable reference: strict assignment throws ReferenceError.
		{"strict undeclared ident", `"use strict"; var r=0; try{ zzz=1 }catch(e){ r=e instanceof ReferenceError?1:2 } r`, 1},
		{"strict undeclared dstr", `"use strict"; var r=0; try{ ({a}={a:1}) }catch(e){ r=e instanceof ReferenceError?1:2 } r`, 1},
		// Declared / existing bindings keep working in strict mode.
		{"strict declared var", `"use strict"; var x; x=5; x`, 5},
		{"strict existing global", `"use strict"; globalThis.foo=1; foo=7; foo`, 7},
		// Sloppy mode is unchanged: undeclared assignment creates a global; readonly is silently ignored.
		{"sloppy undeclared creates", `qqq=9; qqq`, 9},
		{"sloppy readonly silent", `Math.PI=1; Math.PI>3.14&&Math.PI<3.15?1:0`, 1},
		// Built-in constants are non-enumerable.
		{"consts not enumerable", `var n=0; for(var k in this){ if(k==="NaN"||k==="undefined"||k==="Infinity") n++ } n`, 0},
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
