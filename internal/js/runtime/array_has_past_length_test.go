package runtime

import "testing"

// HasProperty of an index past an array's length is not its dense store's: a packed cell's slots past
// the length are raw slack, so a callback that pops or truncates the array mid-iteration leaves
// indexes filter, map and the others must skip, as node does.
func TestArrayHasPastLength(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"filter after pop", `(function () { var a = [1, 2, 3, 4, 5]; a.push(6); var r = a.filter(function (v, i) { if (i == 0) { a.pop(); a.pop(); } return true; }); return r.length + ":" + r.join(","); })()`, "4:1,2,3,4"},
		{"map after pop", `(function () { var a = [1.5, 2.5, 3.5]; a.push(4.5); var r = a.map(function (v, i) { if (i == 0) a.pop(); return v; }); return r.length + ":" + r.join(",") + ":" + (3 in r); })()`, "4:1.5,2.5,3.5,:false"},
		{"in after pop", `(function () { var a = [1, 2, 3]; a.push(4); a.pop(); return (3 in a) + ":" + a[3] + ":" + a.indexOf(4) + ":" + a.includes(4); })()`, "false:undefined:-1:false"},
		{"filter after truncate", `(function () { var a = [1, 2, 3, 4, 6]; var r = a.filter(function () { a.length = 2; return true; }); return r.length; })()`, "2"},
		{"forEach after truncate", `(function () { var a = [1, 2, 3, 4]; a.push(5); var seen = []; a.forEach(function (v, i) { if (i == 1) a.length = 2; seen.push(i); }); return seen.join(","); })()`, "0,1"},
		{"inherited past length", `(function () { var a = [1, 2, 3]; a.push(4); a.pop(); Array.prototype[3] = "p"; var r = a.filter(function (v, i) { if (i == 0) a.length = 3; return true; }); delete Array.prototype[3]; return r.join(","); })()`, "1,2,3"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, c.src)
			if bc != c.want || nat != c.want {
				t.Fatalf("bytecode=%q native=%q, want %q", bc, nat, c.want)
			}
		})
	}
}
