package js

import (
	"strconv"
	"strings"
	"testing"
)

// TestBuiltinReadsInterceptorAcrossCollection runs builtins over an array-like object whose items an
// interceptor reads through a JS function that allocates enough to collect: what each builtin holds
// in Go alone (the array it builds) must live through it.
func TestBuiltinReadsInterceptorAcrossCollection(t *testing.T) {
	const n = 40
	var items []string
	for i := range n {
		items = append(items, "v"+strconv.Itoa(i)+":20000")
	}
	want := strings.Join(items, ",")
	for name, script := range map[string]string{
		"map":    `Array.prototype.map.call(list, (x) => x).join()`,
		"filter": `Array.prototype.filter.call(list, () => true).join()`,
		"slice":  `Array.prototype.slice.call(list).join()`,
	} {
		t.Run(name, func(t *testing.T) {
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			item, err := r.RunScript("item.js", `(i) => { let a = []; for (let k = 0; k < 20000; k++) a.push({ k, s: 'x' + k }); return 'v' + i + ':' + a.length; }`)
			if err != nil {
				t.Fatal(err)
			}
			tmpl := r.NewObjectTemplate()
			tmpl.SetHandler(nil, &callingIndexed{item: item, n: n})
			proto, err := r.RunScript("proto.js", "({})")
			if err != nil {
				t.Fatal(err)
			}
			list, err := tmpl.NewInstance(proto)
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Set("list", list); err != nil {
				t.Fatal(err)
			}
			v, err := r.RunScript("builtin.js", `list.length = `+strconv.Itoa(n)+`; `+script)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != want {
				t.Fatalf("got %.200q\nwant %.200q", got, want)
			}
		})
	}
}
