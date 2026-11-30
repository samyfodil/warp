package runtime

import "testing"

// splice on a dense array with every element from start on present moves its store directly
// (spliceDense); holes, attributes, a non-writable length, a subclass or more items than removed take
// the spec's path. Results, the arrays left behind and the removed arrays match node.
func TestSpliceDense(t *testing.T) {
	show := `function show(a) { const r = []; for (let i = 0; i < a.length; i++) r.push(i in a ? String(a[i]) : "_"); return a.length + "[" + r.join(",") + "]"; }`
	for _, c := range []struct{ name, src, want string }{
		{"remove middle", `(function () { ` + show + ` const a = [1, 2, 3, 4, 5]; const r = a.splice(1, 2); return show(a) + show(r); })()`, "3[1,4,5]2[2,3]"},
		{"remove to end", `(function () { ` + show + ` const a = ["a", "b", "c"]; const r = a.splice(1); return show(a) + show(r); })()`, "1[a]2[b,c]"},
		{"negative start", `(function () { ` + show + ` const a = [1.5, 2.5, 3.5, 4.5]; const r = a.splice(-2, 1); return show(a) + show(r); })()`, "3[1.5,2.5,4.5]1[3.5]"},
		{"replace fewer", `(function () { ` + show + ` const a = [{}, "x", 3, null, undefined]; const r = a.splice(1, 3, "y"); return show(a) + show(r); })()`, "3[[object Object],y,undefined]3[x,3,null]"},
		{"replace same", `(function () { ` + show + ` const a = [1, 2, 3]; const r = a.splice(0, 2, "p", "q"); return show(a) + show(r); })()`, "3[p,q,3]2[1,2]"},
		{"insert more", `(function () { ` + show + ` const a = [1, 2, 3]; const r = a.splice(1, 1, 7, 8, 9); return show(a) + show(r); })()`, "5[1,7,8,9,3]1[2]"},
		{"zero count", `(function () { ` + show + ` const a = [1, 2]; const r = a.splice(5, 0); const r2 = a.splice(1, 0); return show(a) + show(r) + show(r2); })()`, "2[1,2]0[]0[]"},
		{"hole before start", `(function () { ` + show + ` const a = [1, , 3, 4]; const r = a.splice(2, 1); return show(a) + show(r); })()`, "3[1,_,4]1[3]"},
		{"hole after start", `(function () { ` + show + ` const a = [1, 2, , 4]; const r = a.splice(0, 1); return show(a) + show(r); })()`, "3[2,_,4]1[1]"},
		{"inherited hole", `(function () { ` + show + ` const a = [1, , 3]; Array.prototype[1] = "P"; const r = a.splice(0, 2); delete Array.prototype[1]; return show(a) + show(r); })()`, "1[3]2[1,P]"},
		{"frozen", `(function () { const a = Object.freeze([1, 2, 3]); try { a.splice(0, 1); } catch (e) { return e.constructor.name + " " + a.length; } return "no throw"; })()`, "TypeError 3"},
		{"sealed", `(function () { const a = Object.seal([1, 2, 3]); try { a.splice(0, 1); } catch (e) { return e.constructor.name + " " + a.join(","); } return "no throw"; })()`, "TypeError 2,3,3"},
		{"accessor element", `(function () { const a = [1, 2, 3]; let n = 0; Object.defineProperty(a, 2, { get() { n++; return 9; }, configurable: true }); const r = a.splice(0, 1); return a.join(",") + ";" + r + ";" + n; })()`, "2,9;1;1"},
		{"non-writable length", `(function () { const a = [1, 2, 3]; Object.defineProperty(a, "length", { writable: false }); try { a.splice(0, 1); } catch (e) { return e.constructor.name + " " + a.length; } return "no throw"; })()`, "TypeError 3"},
		{"subclass", `(function () { class A extends Array {} const a = A.from([1, 2, 3]); const r = a.splice(0, 2); return (r instanceof A) + ":" + a.join(",") + ":" + r.join(","); })()`, "true:3:1,2"},
		{"push after", `(function () { ` + show + ` const a = ["a", "b", "c", "d"]; a.splice(1, 2); a.push("e"); a.length = 5; return show(a); })()`, "5[a,d,e,_,_]"},
		{"numbers keep packed", `(function () { const a = [1, 2, 3, 4]; a.splice(1, 1); a.push(5.5); return a.join(",") + ":" + a.indexOf(5.5) + ":" + a.includes(undefined); })()`, "1,3,4,5.5:3:false"},
		{"hot queue", `(function () {
			const q = [];
			let n = 0;
			for (let i = 0; i < 5000; i++) { q.push({ i }, i); n += q.splice(0, 1)[0] === i ? 1 : 0; if (q.length > 50) q.splice(10, 30); }
			return n + ":" + q.length;
		})()`, "0:50"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, c.src)
			if bc != c.want || nat != c.want {
				t.Fatalf("bytecode=%q native=%q, want %q", bc, nat, c.want)
			}
		})
	}
}
