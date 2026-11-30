package runtime

// Regression tests for the `length > cap` fault class on dense element cells: growElemLength extends
// the length without growing dense storage, and mem.ReadSlot is bounds-checked against the arena, not
// the cell. Every `want` is node's own answer.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestZZLengthPastCapClass(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"propertyIsEnumerable past cap", `(function(){var a=[1,2,3]; a.length=4000000; return String(a.propertyIsEnumerable(3999999));})()`, "false"},
		// node says TRUE: the sparse index IS a real own property, living in the named entries.
		{"propertyIsEnumerable sparse index", `(function(){var a=[]; a[134217728]=1; return String(a.propertyIsEnumerable("134217728"));})()`, "true"},
		{"propertyIsEnumerable in range", `(function(){var a=[1,2,3]; a.length=64; return String(a.propertyIsEnumerable(50));})()`, "false"},
		{"propertyIsEnumerable real index", `(function(){var a=[1,2,3]; return String(a.propertyIsEnumerable(1));})()`, "true"},
		{"spread past cap", `(function(){var a=[1,2,3]; a.length=64; return String(Object.keys({...a}).length);})()`, "3"},
		{"spread new Array(5)", `(function(){return String(Object.keys({...new Array(5)}).length);})()`, "0"},
		{"spread normal array", `(function(){var a=[1,2,3]; return String(Object.keys({...a}).length);})()`, "3"},
		{"rest destructure past cap", `(function(){var a=[1,2,3]; a.length=10; var [x,...r]=a; return String(r.length);})()`, "9"},
		{"keys past cap", `(function(){var a=[1,2,3]; a.length=64; return String(Object.keys(a).length);})()`, "3"},
		{"in operator past cap", `(function(){var a=[1,2,3]; a.length=64; return String(50 in a);})()`, "false"},
		{"hasOwnProperty past cap", `(function(){var a=[1,2,3]; a.length=64; return String(a.hasOwnProperty(50));})()`, "false"},
		// targetOwnFlags had the same length-bounded shape, and its answer feeds the ownKeys invariant.
		{"proxy keys sparse", `(function(){var a=[1,2,3]; a[134217728]=1; var p=new Proxy(a,{ownKeys(t){return Reflect.ownKeys(t)}}); return String(Object.keys(p).length);})()`, "4"},
		{"proxy keys past cap", `(function(){var b=[1,2,3]; b.length=64; var q=new Proxy(b,{ownKeys(t){return Reflect.ownKeys(t)}}); return String(Object.keys(q).length);})()`, "3"},
		{"getOwnPropertyDescriptor past cap", `(function(){var b=[1,2,3]; b.length=64; return String(Object.getOwnPropertyDescriptor(b,50));})()`, "undefined"},
		{"join past cap", `(function(){var a=[1,2,3]; a.length=6; return a.join(",");})()`, "1,2,3,,,"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("PANIC — uncaught in production: %v", r)
				}
			}()
			got, m, err := runAppendOne(t, tc.src)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if !got.IsString() {
				t.Fatalf("result kind=%d, want a string", got.Kind)
			}
			if s := m.ReadString(got.Ref()); s != tc.want {
				t.Errorf("got %q, want %q (node's answer)", s, tc.want)
			}
		})
	}
	_ = mem.New
}
