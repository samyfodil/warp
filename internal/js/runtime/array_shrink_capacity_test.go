package runtime

import "testing"

// A truncated array keeps its elements cell's capacity: the slots past the new length are holes again
// (a packed cell's slack stays raw), so a length grown back reads holes, accessors and
// non-configurable elements past it behave as ArraySetLength says, and a truncate-then-push loop
// reuses the cell instead of reallocating it on every push. The results match node.
func TestArrayShrinkKeepsCapacity(t *testing.T) {
	show := `function show(a) { const r = []; for (let i = 0; i < a.length; i++) r.push(i in a ? String(a[i]) : "_"); return a.length + ":" + r.join(","); }`
	for _, c := range []struct{ name, src, want string }{
		{"numbers regrown", `(function () { ` + show + ` const a = [1, 2, 3, 4]; a.length = 2; a.length = 4; return show(a); })()`, "4:1,2,_,_"},
		{"doubles regrown", `(function () { ` + show + ` const a = [1.5, 2.5, 3.5]; a.length = 1; a.length = 3; return show(a) + ";" + a.indexOf(undefined); })()`, "3:1.5,_,_;-1"},
		{"objects after delete", `(function () { ` + show + ` const a = [{}, "x", "y", "z"]; delete a[1]; a.length = 2; a.length = 4; return show(a); })()`, "4:[object Object],_,_,_"},
		{"accessor element dropped", `(function () { ` + show + `
			const a = ["a", "b", "c", "d"];
			Object.defineProperty(a, 3, { get() { return 9; }, configurable: true });
			a.length = 1; a.length = 5;
			return show(a) + ";" + Object.keys(a).join(",");
		})()`, "5:a,_,_,_,_;0"},
		{"non-configurable stops", `(function () { ` + show + `
			const a = ["a", "b", "c", "d"];
			Object.defineProperty(a, 2, { value: "C", configurable: false });
			a.length = 0;
			let threw = false;
			try { (function () { "use strict"; a.length = 1; })(); } catch (e) { threw = e instanceof TypeError; }
			return show(a) + ";" + threw;
		})()`, "3:a,b,C;true"},
		{"push after truncate", `(function () { ` + show + ` const a = ["p", "q", "r"]; a.length = 1; a.push("s"); a[4] = "t"; return show(a); })()`, "5:p,s,_,_,t"},
		{"splice tail then push", `(function () {
			const a = [];
			let n = 0;
			for (let i = 0; i < 3000; i++) { a.push({ i }, "x"); n += a.splice(a.length - 1, 1).length; }
			return n + ":" + a.length + ":" + a[2999].i;
		})()`, "3000:3000:2999"},
		{"delete truncate push", `(function () {
			const a = [];
			for (let i = 0; i < 3000; i++) { a.push(i, "y"); delete a[a.length - 1]; a.length = a.length - 1; }
			return a.length + ":" + a[2999] + ":" + (a.length - 1 in a);
		})()`, "3000:2999:true"},
		{"for-in and forEach", `(function () {
			const a = ["a", "b", "c", "d", "e"];
			delete a[0]; a.length = 3; a.length = 6;
			const keys = []; for (const k in a) keys.push(k);
			const seen = []; a.forEach((v, i) => seen.push(i));
			return keys.join(",") + ";" + seen.join(",");
		})()`, "1,2;1,2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, c.src)
			if bc != c.want || nat != c.want {
				t.Fatalf("bytecode=%q native=%q, want %q", bc, nat, c.want)
			}
		})
	}
}

// push, unshift and splice set length after their element writes; on a genuine array whose length
// already is that value the Set changes nothing, and a non-writable length still throws, as node.
func TestArraySameLengthSet(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"push", `(function () { const a = [1]; const n = a.push(2, 3); return n + ":" + a.join(","); })()`, "3:1,2,3"},
		{"push non-writable", `(function () { const a = [1]; Object.defineProperty(a, "length", { writable: false }); try { a.push(); } catch (e) { return e.constructor.name + ":" + a.length; } return "no throw"; })()`, "TypeError:1"},
		{"push none", `(function () { const a = [1, 2]; return a.push() + ":" + a.length; })()`, "2:2"},
		{"unshift none frozen", `(function () { const a = Object.freeze([1]); try { a.unshift(); } catch (e) { return e.constructor.name; } return "no throw"; })()`, "TypeError"},
		{"array-like push", `(function () { const o = { length: 1, 0: "a" }; Array.prototype.push.call(o, "b"); return o.length + ":" + o[1]; })()`, "2:b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, c.src)
			if bc != c.want || nat != c.want {
				t.Fatalf("bytecode=%q native=%q, want %q", bc, nat, c.want)
			}
		})
	}
}
