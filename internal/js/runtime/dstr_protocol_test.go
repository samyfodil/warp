package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestDstrProtocol(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// (A) RequireObjectCoercible: empty/rest object pattern over null/undefined must throw TypeError.
		{"empty obj null", `var r=0; try { (function({}){})(null) } catch(e){ r = e instanceof TypeError?1:2 } r`, 1},
		{"empty obj undef", `var r=0; try { var {} = undefined } catch(e){ r = e instanceof TypeError?1:2 } r`, 1},
		{"rest obj null", `var r=0; try { var {...x} = null } catch(e){ r = e instanceof TypeError?1:2 } r`, 1},
		// (B) array pattern over a custom iterable whose next() throws → that error propagates (not a TypeError).
		{"iter step err", `var r=0; var g={}; g[Symbol.iterator]=function(){return {next:function(){throw 42}}};
			try { var [x] = g } catch(e){ r = e } r`, 42},
		{"iter generator ok", `function* gen(){ yield 1; yield 2; yield 3 } var [a,b]=gen(); a*10+b`, 12},
		{"iter close called", `var n=0; var it={ [Symbol.iterator](){ return this }, next(){ return {value:1,done:false} }, return(){ n=1; return {} } }; var [x]=it; n`, 1},
		// init-throws: default initializer throw propagates.
		{"default throws", `var r=0; function t(){throw 7} try { var {x=t()} = {} } catch(e){ r=e } r`, 7},
		// (C) abrupt completion DURING element binding (default throws / nested pattern throws) closes the
		// iterator — IteratorClose on a throw completion. The pattern's iterator return() runs (n=1).
		{"close on default throw (decl)", `var n=0; var it={ [Symbol.iterator](){ return this }, next(){ return {value:undefined,done:false} }, return(){ n=1; return {} } }; try { var [x = (function(){throw 0})()] = it } catch(e){} n`, 1},
		{"close on default throw (assign)", `var n=0; var it={ [Symbol.iterator](){ return this }, next(){ return {value:undefined,done:false} }, return(){ n=1; return {} } }; var x; try { [x = (function(){throw 0})()] = it } catch(e){} n`, 1},
		{"close on nested pattern throw", `var n=0; var it={ [Symbol.iterator](){ return this }, next(){ return {value:5,done:false} }, return(){ n=1; return {} } }; try { var [[y]] = it } catch(e){} n`, 1},
		{"simple pattern no spurious close", `var n=0; var it={ [Symbol.iterator](){ return this }, next(){ return {value:1,done:true} }, return(){ n=1; return {} } }; var [a]=it; n`, 0},
		// (D) assignment member target — its reference is evaluated BEFORE the iterator is stepped, and a
		// throw there closes the not-yet-stepped iterator (original throw wins).
		{"member key throws before step", `var steps=0; var it={ [Symbol.iterator](){ return this }, next(){ steps++; return {value:1,done:false} }, return(){ return {} } }; var o={}; try { [ o[(function(){throw 0})()] ] = it } catch(e){} steps`, 0},
		{"member key throw closes iterator", `var n=0; var it={ [Symbol.iterator](){ return this }, next(){ return {value:1,done:false} }, return(){ n++; return {} } }; var o={}; var r=0; try { [ o[(function(){throw 42})()] ] = it } catch(e){ r=e } (r===42 && n===1)?1:0`, 1},
		// (E) on a THROW completion, IteratorClose swallows return()'s non-object/throwing result — the
		// original throw (7) wins, not a TypeError.
		{"throw-completion swallows return result", `var n=0; var it={ [Symbol.iterator](){ return this }, next(){ return {value:undefined,done:false} }, return(){ n++ } }; var r=0; try { var [a = (function(){throw 7})()] = it } catch(e){ r=e } (r===7 && n===1)?1:0`, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, c.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", c.src, err)
			}
			if !got.IsNumber() || got.Number() != c.want {
				t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			}
		})
	}
}
