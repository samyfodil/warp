package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestStrictThrowOnFailedSet(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      float64
	}{
		// strict: assigning to a non-writable data property throws TypeError; value unchanged.
		{"strict readonly throws", `"use strict";
			var o={}; Object.defineProperty(o,"p",{value:10,writable:false,configurable:true});
			var r=0; try { o.p = 20 } catch(e){ r = e instanceof TypeError ? 1 : 2 } r*100 + o.p`, 110},
		// strict compound assign to readonly throws.
		{"strict compound readonly", `"use strict";
			var o={}; Object.defineProperty(o,"p",{value:10,writable:false,configurable:true});
			var r=0; try { o.p *= 2 } catch(e){ r = e instanceof TypeError ? 1 : 2 } r`, 1},
		// strict inherited in nested function.
		{"strict nested fn", `"use strict";
			var o={}; Object.defineProperty(o,"p",{value:10,writable:false,configurable:true});
			var f = function(){ o.p = 1 };
			var r=0; try { f() } catch(e){ r = e instanceof TypeError ? 1 : 2 } r`, 1},
		// sloppy: same assignment silently ignored (no throw), value unchanged.
		{"sloppy readonly silent", `var o={}; Object.defineProperty(o,"p",{value:10,writable:false,configurable:true});
			o.p = 20; o.p`, 10},
		// strict: write to non-extensible throws.
		{"strict non-extensible", `"use strict"; var o={}; Object.preventExtensions(o);
			var r=0; try { o.x = 1 } catch(e){ r = e instanceof TypeError ? 1 : 2 } r`, 1},
	} {
		m := mem.New(1<<20, 1<<16)
		v := loadVM(t, m, c.src)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		got, err := v.Run()
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if !got.IsNumber() || got.Number() != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
