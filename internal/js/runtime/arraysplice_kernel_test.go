package runtime

import (
	"strconv"
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// TestArraySpliceKernel: Array.prototype.splice(start[, deleteCount]) removing from a dense array
// whose species is %Array% answers in machine code (negative, fractional, NaN, infinite and huge
// positions, nothing removed, the whole tail, arbitrary element kinds), and hands off holes from start
// on, items to insert, positions to coerce, a subclass, an own constructor, a reassigned
// Array.prototype.constructor or %Array%[@@species] (and answers again once restored), a non-writable
// length, a sealed or frozen array, a non-configurable or accessor element, more than 64 removed, the
// double format and array-likes. The want is what node v26 prints.
func TestArraySpliceKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"splice", `(function () {
var out = [], i, t = 0;
var q = [];
for (i = 0; i < 300; i++) { q.push(i, i + 1, i + 2); var r = q.splice(1, 1); t += r[0] + q.length; if (q.length > 20) t += q.splice(0, 10).length + q.splice(-3).length; }
out.push(t, q.join());
var a = [1, 2, 3, 4, 5, 6];
out.push(JSON.stringify(a.splice(2, 2)), a.join());
out.push(JSON.stringify(a.splice(-2, 1)), a.join());
out.push(JSON.stringify(a.splice(0, 0)), a.join());
out.push(JSON.stringify(a.splice(10, 2)), a.join());
out.push(JSON.stringify(a.splice(1)), a.join());
var b = ["a", {o: 1}, null, undefined, "e", 1.5];
var rb = b.splice(1, 3); out.push(rb.length, rb[0].o, rb[1], rb[2], b.join("|"), Array.isArray(rb), Object.getPrototypeOf(rb) === Array.prototype, 2 in b, b.length);
var pos = [NaN, -0, 0.9, -0.5, Infinity, -Infinity, 2 ** 40, -(2 ** 40), 3.7];
for (i = 0; i < pos.length; i++) { var c = [0, 1, 2, 3, 4]; var rc = c.splice(pos[i], 2); out.push(rc.join() + "/" + c.join()); }
for (i = 0; i < pos.length; i++) { var d = [0, 1, 2, 3, 4]; var rd = d.splice(1, pos[i]); out.push(rd.join() + "/" + d.join()); }
var h = [0, , 2, 3]; out.push(JSON.stringify(h.splice(2, 1)), h.length, 1 in h);
var h2 = [0, 1, , 3]; out.push(JSON.stringify(h2.splice(0, 1)), h2.length, 1 in h2, JSON.stringify(h2));
var ins = [1, 2, 3]; out.push(JSON.stringify(ins.splice(1, 1, "x", "y")), ins.join());
var none = [1, 2]; out.push(JSON.stringify(none.splice()), none.join());
var s1 = [1, 2, 3]; out.push(JSON.stringify(s1.splice("1", "1")), s1.join());
class MyArr extends Array {} var m = MyArr.from([1, 2, 3, 4]); var rm = m.splice(1, 2); out.push(rm instanceof MyArr, rm.join(), m.join());
var own = [1, 2, 3]; own.constructor = function () {}; try { own.splice(0, 1); out.push("own ctor ok"); } catch (e) { out.push(e.constructor.name); }
var ro = [1, 2, 3]; Object.defineProperty(ro, "length", {writable: false}); try { ro.splice(0, 1); } catch (e) { out.push(e.constructor.name, ro.length); }
var fr = Object.freeze([1, 2]); try { fr.splice(0, 1); } catch (e) { out.push(e.constructor.name); }
var se = Object.seal([{s: 1}, {s: 2}, {s: 3}]); try { se.splice(0, 1); out.push("sealed spliced"); } catch (e) { out.push(e.constructor.name, se.length); }
var fo = Object.freeze([{f: 1}, {f: 2}]); try { fo.splice(1, 1); } catch (e) { out.push(e.constructor.name, fo.length); }
var pe = Object.preventExtensions([{p: 1}, {p: 2}, {p: 3}]); out.push(pe.splice(0, 1)[0].p, pe.length, pe[0].p);
var nc = [{n: 1}, {n: 2}, {n: 3}]; Object.defineProperty(nc, 2, {configurable: false}); try { nc.splice(1, 1); } catch (e) { out.push(e.constructor.name, nc.length); }
var acc = [{a: 1}, {a: 2}, {a: 3}]; Object.defineProperty(acc, 2, {get: function () { out.push("get ran"); return 9; }, configurable: true}); out.push(JSON.stringify(acc.splice(1, 1)), acc.length);
var big = []; for (i = 0; i < 100; i++) big.push(i); out.push(big.splice(10, 70).length, big.length, big[10], big[29]);
var dbl = [1.5, 2.5, 3.5]; out.push(JSON.stringify(dbl.splice(1, 1)), dbl.join());
out.push(JSON.stringify(Array.prototype.splice.call({length: 3, 0: "a", 1: "b", 2: "c"}, 1, 1)));
var saved = Array.prototype.constructor; Array.prototype.constructor = MyArr; var e1 = [1, 2, 3].splice(0, 1); out.push(e1 instanceof MyArr); Array.prototype.constructor = saved;
var e2 = [1, 2, 3].splice(0, 1); out.push(e2 instanceof MyArr, Array.isArray(e2));
var sp = Object.getOwnPropertyDescriptor(Array, Symbol.species); Object.defineProperty(Array, Symbol.species, {get: function () { return MyArr; }, configurable: true}); var e3 = [1, 2, 3].splice(0, 1); out.push(e3 instanceof MyArr); Object.defineProperty(Array, Symbol.species, sp);
var e4 = [1, 2, 3].splice(0, 1); out.push(e4 instanceof MyArr, e4.join());
return JSON.stringify(out);
})()`,
		`[48826,"293,295,296,295,296,297,297,298,299,298,299,300,299,300,301","[3,4]","1,2,5,6","[5]","1,2,6","[]","1,2,6","[]","1,2,6","[2,6]","1",3,1,null,null,"a|e|1.5",true,true,true,3,"0,1/2,3,4","0,1/2,3,4","0,1/2,3,4","0,1/2,3,4","/0,1,2,3,4","0,1/2,3,4","/0,1,2,3,4","0,1/2,3,4","3,4/0,1,2","/0,1,2,3,4","/0,1,2,3,4","/0,1,2,3,4","/0,1,2,3,4","1,2,3,4/0","/0,1,2,3,4","1,2,3,4/0","/0,1,2,3,4","1,2,3/0,4","[2]",3,false,"[0]",3,false,"[1,null,3]","[2]","1,x,y,3","[]","1,2","[2]","1,3",true,"2,3","1,4","own ctor ok","TypeError",3,"TypeError","TypeError",3,"TypeError",2,1,2,2,"TypeError",3,"get ran","[{\"a\":2}]",2,70,30,80,99,"[2.5]","1.5,3.5","[\"b\"]",true,false,true,true,false,"1"]`}})
}

// TestArraySpliceCoreEntry: splice's kernel is a Core kernel, so its Go entry answers every call the
// machine code does not take (an empty or holey array, a position to coerce) through the Go
// builtin instead of throwing that the kernel declined.
func TestArraySpliceCoreEntry(t *testing.T) {
	vm := kbuildVM(t)
	cases := []struct{ self, args, want string }{
		{"[]", "", "[]|[]"},
		{"[]", "0, null", "[]|[]"},
		{"[1, , 3]", "0, 2", "[1,null]|[3]"},
		{"[1, 2, 3]", "{valueOf() { return 1 }}, 1", "[2]|[1,3]"},
	}
	for _, c := range cases {
		list := c.self
		if c.args != "" {
			list += ", " + c.args
		}
		parts := coreEval(t, vm, "__sp = ["+list+"]; __sp")
		self, _ := vm.getMember(parts.Ref(), "0")
		var args []value.Value
		n, _ := vm.getMember(parts.Ref(), "length")
		for i := 1; i < int(n.Number()); i++ {
			a, _ := vm.getMember(parts.Ref(), strconv.Itoa(i))
			args = append(args, a)
		}
		got, err := arrayPrototypeSpliceFn(vm, self, args)
		if err != nil {
			t.Fatalf("%s.splice(%s): %s", c.self, c.args, coreThrown(t, vm, err))
		}
		vm.setMember(vm.globalObj, "__r", got)
		vm.setMember(vm.globalObj, "__s", self)
		if s := vm.toString(coreEval(t, vm, "JSON.stringify(__r) + '|' + JSON.stringify(__s)")); s != c.want {
			t.Fatalf("%s.splice(%s) = %s, want %s", c.self, c.args, s, c.want)
		}
	}
}

// TestArraySpliceShrunkByStart: a start whose conversion shrinks the array removes deleteCount from
// the length read before it and sets the length from that one, as node prints (0 and 101), where the
// dense path used to wrap the length to 2^32 - 100.
func TestArraySpliceShrunkByStart(t *testing.T) {
	vm := kbuildVM(t)
	got := vm.toString(coreEval(t, vm, "var a = [1]; a[100] = 2; var r = a.splice({valueOf() { a.length = 1; return 0 }}); a.length + '|' + r.length"))
	if got != "0|101" {
		t.Fatalf("got %s, want 0|101", got)
	}
}
