//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestCoreArrayBufferTransfer: resize, transfer, transferToFixedLength and slice answer as node does,
// whether the kernel or Go does the work: bytes kept and zeroed, resizability and maximum, the source
// detached with its views out of bounds, a length that is not a Number, a buffer of a million bytes
// and more (Go's), a subclass, a species constructor, and every TypeError and RangeError.
func TestCoreArrayBufferTransfer(t *testing.T) {
	runCoreCases(t, []coreCase{{`var out = [];
function bytes(ab) { return Array.prototype.join.call(new Uint8Array(ab), ','); }
function info(ab) { return ab.byteLength + '/' + ab.maxByteLength + '/' + ab.resizable + '/' + ab.detached; }
function tr(f) { try { var r = f(); return r; } catch (e) { return e.constructor.name; } }
function mk(n, max) { var a = max === undefined ? new ArrayBuffer(n) : new ArrayBuffer(n, {maxByteLength: max}); var u = new Uint8Array(a); for (var i = 0; i < n; i++) u[i] = i * 7 + 1; return a; }
// resize
var r = mk(4, 16); var v = new Uint8Array(r); out.push(info(r), v.length);
r.resize(10); out.push(info(r), bytes(r), v.length);
r.resize(2); out.push(info(r), bytes(r), v.length);
r.resize(8); out.push(info(r), bytes(r));
r.resize(16); out.push(info(r), bytes(r));
r.resize(0); out.push(info(r), v.length); r.resize(3); out.push(bytes(r));
out.push(tr(function () { r.resize(17); }), tr(function () { r.resize(-1); }), tr(function () { r.resize(NaN); }), info(r));
out.push(String(r.resize()), info(r));
r.resize(5.9); out.push(info(r));
out.push(tr(function () { r.resize('7'); }), info(r), tr(function () { r.resize({valueOf: function () { return 4; }}); }), info(r));
out.push(tr(function () { mk(4).resize(2); }), tr(function () { ArrayBuffer.prototype.resize.call({}, 1); }), tr(function () { ArrayBuffer.prototype.resize.call(new SharedArrayBuffer(8, {maxByteLength: 16}), 1); }));
var d = mk(4, 8); d.transfer(); out.push(tr(function () { d.resize(2); }));
out.push(tr(function () { r.resize(Infinity); }), tr(function () { r.resize(2 ** 53); }), tr(function () { r.resize(2 ** 32); }), info(r));
var lt = new Uint8Array(mk(4, 8)), fx = new Uint8Array(lt.buffer, 0, 4); lt.buffer.resize(2); out.push(lt.length, fx.length, fx.byteLength); lt.buffer.resize(6); out.push(lt.length, fx.length);
// transfer
function t1(a, args, name) { var b = tr(function () { return a[name].apply(a, args); }); return typeof b === 'string' ? b : info(b) + ' ' + bytes(b) + ' | ' + info(a); }
['transfer', 'transferToFixedLength'].forEach(function (nm) {
  [[], [undefined], [0], [2], [4], [6], [20], [16], [17], [5.7], ['3'], [-1], [NaN], [Infinity]].forEach(function (args) {
    out.push(nm + JSON.stringify(args.map(String)) + ' fixed ' + t1(mk(4), args, nm));
    out.push(nm + JSON.stringify(args.map(String)) + ' resiz ' + t1(mk(4, 16), args, nm));
  });
});
var s = mk(4, 8), sv = new Uint8Array(s), sl = new Uint8Array(s, 1, 2), t = s.transfer(6);
out.push(sv.length, sl.length, sv.byteLength, sl.byteOffset, s.detached, s.byteLength, s.maxByteLength, s.resizable, t.resizable, t.maxByteLength, bytes(t), t === s);
out.push(tr(function () { s.transfer(); }), tr(function () { s.transferToFixedLength(); }), tr(function () { s.resize(1); }), tr(function () { s.slice(); }));
out.push(tr(function () { ArrayBuffer.prototype.transfer.call({}); }), tr(function () { ArrayBuffer.prototype.transferToFixedLength.call(new SharedArrayBuffer(2)); }), tr(function () { ArrayBuffer.prototype.transfer.call(new SharedArrayBuffer(2)); }));
out.push(Object.getPrototypeOf(mk(1).transfer()) === ArrayBuffer.prototype, mk(1).transfer.length, mk(1).transferToFixedLength.length, mk(1).resize.length);
var ob = mk(2); ob.foo = 1; var ob2 = ob.transfer(); out.push(ob2.foo, ob.foo);
class MyAB extends ArrayBuffer {} var my = new MyAB(4); var my2 = my.transfer(); out.push(my2.constructor === ArrayBuffer, my2 instanceof MyAB);
var big = new ArrayBuffer(1100000); new Uint8Array(big)[1099999] = 5; var big2 = big.transfer(); out.push(info(big), new Uint8Array(big2)[1099999], info(big.constructor === ArrayBuffer ? big2.transferToFixedLength(1100001) : big));
var sm = new ArrayBuffer(8, {maxByteLength: 1100000}); var sm2 = sm.transfer(); out.push(info(sm2));
var e0 = new ArrayBuffer(0); out.push(info(e0.transfer()), info(new ArrayBuffer(0, {maxByteLength: 0}).transfer()));
var dv = new DataView(mk(4)); var dvb = dv.buffer.transfer(); out.push(tr(function () { return dv.byteLength; }), tr(function () { return dv.getUint8(0); }));
var q = mk(4, 8), qv = new Uint8Array(q); var q2 = q.transfer(8); out.push(qv.length, bytes(q2), q2.resizable, q2.maxByteLength);
out.push(tr(function () { return mk(4, 8).transfer(9); }), tr(function () { return mk(4, 8).transferToFixedLength(9).byteLength; }));
var cnt = 0, lenObj = {valueOf: function () { cnt++; return 3; }}; var ab3 = mk(5); var ab3t = ab3.transfer(lenObj); out.push(cnt, info(ab3t), info(ab3));
var ab4 = mk(5); out.push(tr(function () { return ab4.transfer({valueOf: function () { ab4.transfer(); return 2; }}); }));
var ab5 = mk(5, 9); out.push(tr(function () { return ab5.transfer({valueOf: function () { ab5.resize(1); return 3; }}).byteLength; }), info(ab5));
// slice
function sl2(a, args) { var b = tr(function () { return a.slice.apply(a, args); }); return typeof b === 'string' ? b : info(b) + ' ' + bytes(b); }
[[], [1], [1, 3], [-2], [-2, -1], [3, 1], [0, 100], [100], [-100, 2], ['1', '3'], [NaN, 2], [undefined, undefined], [1.9, 3.2], [Infinity], [-Infinity, 2], [0, -Infinity], [2, undefined], [null, 3]].forEach(function (a) {
  out.push('slice' + JSON.stringify(a.map(String)) + ' ' + sl2(mk(6), a) + ' ' + sl2(mk(6, 12), a));
});
var sa = mk(4); out.push(Object.getPrototypeOf(sa.slice()) === ArrayBuffer.prototype, sa.slice() !== sa, tr(function () { return ArrayBuffer.prototype.slice.call({}); }), tr(function () { return ArrayBuffer.prototype.slice.call(new SharedArrayBuffer(4)); }), ArrayBuffer.prototype.slice.length);
var sd = mk(4); sd.transfer(); out.push(tr(function () { return sd.slice(); }));
var ss = new MyAB(4); out.push(ss.slice() instanceof MyAB, ss.slice(1).byteLength);
var rs = mk(8, 16); out.push(tr(function () { return rs.slice({valueOf: function () { rs.resize(2); return 1; }}).byteLength; }));
var ca = mk(4); ca.constructor = {[Symbol.species]: function (n) { return new ArrayBuffer(n + 3); }}; out.push(ca.slice(1).byteLength);
var cb = mk(4); cb.constructor = undefined; out.push(cb.slice(1).byteLength);
var cc = mk(4); cc.constructor = {}; out.push(tr(function () { return cc.slice(1).byteLength; }));
var cd = mk(4); cd.constructor = {[Symbol.species]: function (n) { return cd; }}; out.push(tr(function () { return cd.slice(1).byteLength; }));
var ce = mk(4); ce.constructor = {[Symbol.species]: function (n) { return new ArrayBuffer(1); }}; out.push(tr(function () { return ce.slice(1).byteLength; }));
var cf = mk(4); ce.constructor = 1; out.push(tr(function () { cf.constructor = 3; return cf.slice(1).byteLength; }));
var ex = Object.getOwnPropertyDescriptor(ArrayBuffer, Symbol.species); out.push(typeof ex.get);
var big3 = new ArrayBuffer(1100000); new Uint8Array(big3)[1099999] = 9; var bs3 = big3.slice(1); out.push(bs3.byteLength, new Uint8Array(bs3)[1099998]);
var oo = mk(3); oo.slice(); oo.x = 1; out.push(String(oo.slice().x));
out.join('\n')`, `4/16/true/false
4
10/16/true/false
1,8,15,22,0,0,0,0,0,0
10
2/16/true/false
1,8
2
8/16/true/false
1,8,0,0,0,0,0,0
16/16/true/false
1,8,0,0,0,0,0,0,0,0,0,0,0,0,0,0
0/16/true/false
0
0,0,0
RangeError
RangeError

0/16/true/false
undefined
0/16/true/false
5/16/true/false

7/16/true/false

4/16/true/false
TypeError
TypeError
TypeError
TypeError
RangeError
RangeError
RangeError
4/16/true/false
2
0
0
6
4
transfer[] fixed 4/4/false/false 1,8,15,22 | 0/0/false/true
transfer[] resiz 4/16/true/false 1,8,15,22 | 0/0/true/true
transfer["undefined"] fixed 4/4/false/false 1,8,15,22 | 0/0/false/true
transfer["undefined"] resiz 4/16/true/false 1,8,15,22 | 0/0/true/true
transfer["0"] fixed 0/0/false/false  | 0/0/false/true
transfer["0"] resiz 0/16/true/false  | 0/0/true/true
transfer["2"] fixed 2/2/false/false 1,8 | 0/0/false/true
transfer["2"] resiz 2/16/true/false 1,8 | 0/0/true/true
transfer["4"] fixed 4/4/false/false 1,8,15,22 | 0/0/false/true
transfer["4"] resiz 4/16/true/false 1,8,15,22 | 0/0/true/true
transfer["6"] fixed 6/6/false/false 1,8,15,22,0,0 | 0/0/false/true
transfer["6"] resiz 6/16/true/false 1,8,15,22,0,0 | 0/0/true/true
transfer["20"] fixed 20/20/false/false 1,8,15,22,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0 | 0/0/false/true
transfer["20"] resiz RangeError
transfer["16"] fixed 16/16/false/false 1,8,15,22,0,0,0,0,0,0,0,0,0,0,0,0 | 0/0/false/true
transfer["16"] resiz 16/16/true/false 1,8,15,22,0,0,0,0,0,0,0,0,0,0,0,0 | 0/0/true/true
transfer["17"] fixed 17/17/false/false 1,8,15,22,0,0,0,0,0,0,0,0,0,0,0,0,0 | 0/0/false/true
transfer["17"] resiz RangeError
transfer["5.7"] fixed 5/5/false/false 1,8,15,22,0 | 0/0/false/true
transfer["5.7"] resiz 5/16/true/false 1,8,15,22,0 | 0/0/true/true
transfer["3"] fixed 3/3/false/false 1,8,15 | 0/0/false/true
transfer["3"] resiz 3/16/true/false 1,8,15 | 0/0/true/true
transfer["-1"] fixed RangeError
transfer["-1"] resiz RangeError
transfer["NaN"] fixed 0/0/false/false  | 0/0/false/true
transfer["NaN"] resiz 0/16/true/false  | 0/0/true/true
transfer["Infinity"] fixed RangeError
transfer["Infinity"] resiz RangeError
transferToFixedLength[] fixed 4/4/false/false 1,8,15,22 | 0/0/false/true
transferToFixedLength[] resiz 4/4/false/false 1,8,15,22 | 0/0/true/true
transferToFixedLength["undefined"] fixed 4/4/false/false 1,8,15,22 | 0/0/false/true
transferToFixedLength["undefined"] resiz 4/4/false/false 1,8,15,22 | 0/0/true/true
transferToFixedLength["0"] fixed 0/0/false/false  | 0/0/false/true
transferToFixedLength["0"] resiz 0/0/false/false  | 0/0/true/true
transferToFixedLength["2"] fixed 2/2/false/false 1,8 | 0/0/false/true
transferToFixedLength["2"] resiz 2/2/false/false 1,8 | 0/0/true/true
transferToFixedLength["4"] fixed 4/4/false/false 1,8,15,22 | 0/0/false/true
transferToFixedLength["4"] resiz 4/4/false/false 1,8,15,22 | 0/0/true/true
transferToFixedLength["6"] fixed 6/6/false/false 1,8,15,22,0,0 | 0/0/false/true
transferToFixedLength["6"] resiz 6/6/false/false 1,8,15,22,0,0 | 0/0/true/true
transferToFixedLength["20"] fixed 20/20/false/false 1,8,15,22,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0 | 0/0/false/true
transferToFixedLength["20"] resiz 20/20/false/false 1,8,15,22,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0 | 0/0/true/true
transferToFixedLength["16"] fixed 16/16/false/false 1,8,15,22,0,0,0,0,0,0,0,0,0,0,0,0 | 0/0/false/true
transferToFixedLength["16"] resiz 16/16/false/false 1,8,15,22,0,0,0,0,0,0,0,0,0,0,0,0 | 0/0/true/true
transferToFixedLength["17"] fixed 17/17/false/false 1,8,15,22,0,0,0,0,0,0,0,0,0,0,0,0,0 | 0/0/false/true
transferToFixedLength["17"] resiz 17/17/false/false 1,8,15,22,0,0,0,0,0,0,0,0,0,0,0,0,0 | 0/0/true/true
transferToFixedLength["5.7"] fixed 5/5/false/false 1,8,15,22,0 | 0/0/false/true
transferToFixedLength["5.7"] resiz 5/5/false/false 1,8,15,22,0 | 0/0/true/true
transferToFixedLength["3"] fixed 3/3/false/false 1,8,15 | 0/0/false/true
transferToFixedLength["3"] resiz 3/3/false/false 1,8,15 | 0/0/true/true
transferToFixedLength["-1"] fixed RangeError
transferToFixedLength["-1"] resiz RangeError
transferToFixedLength["NaN"] fixed 0/0/false/false  | 0/0/false/true
transferToFixedLength["NaN"] resiz 0/0/false/false  | 0/0/true/true
transferToFixedLength["Infinity"] fixed RangeError
transferToFixedLength["Infinity"] resiz RangeError
0
0
0
0
true
0
0
true
true
8
1,8,15,22,0,0
false
TypeError
TypeError
TypeError
TypeError
TypeError
TypeError
TypeError
true
0
0
1

1
true
false
0/0/false/true
5
1100001/1100001/false/false
8/1100000/true/false
0/0/false/false
0/0/true/false
TypeError
TypeError
0
1,8,15,22,0,0,0,0
true
8
RangeError
9
1
3/3/false/false
0/0/false/true
TypeError
3
0/0/true/true
slice[] 6/6/false/false 1,8,15,22,29,36 6/6/false/false 1,8,15,22,29,36
slice["1"] 5/5/false/false 8,15,22,29,36 5/5/false/false 8,15,22,29,36
slice["1","3"] 2/2/false/false 8,15 2/2/false/false 8,15
slice["-2"] 2/2/false/false 29,36 2/2/false/false 29,36
slice["-2","-1"] 1/1/false/false 29 1/1/false/false 29
slice["3","1"] 0/0/false/false  0/0/false/false 
slice["0","100"] 6/6/false/false 1,8,15,22,29,36 6/6/false/false 1,8,15,22,29,36
slice["100"] 0/0/false/false  0/0/false/false 
slice["-100","2"] 2/2/false/false 1,8 2/2/false/false 1,8
slice["1","3"] 2/2/false/false 8,15 2/2/false/false 8,15
slice["NaN","2"] 2/2/false/false 1,8 2/2/false/false 1,8
slice["undefined","undefined"] 6/6/false/false 1,8,15,22,29,36 6/6/false/false 1,8,15,22,29,36
slice["1.9","3.2"] 2/2/false/false 8,15 2/2/false/false 8,15
slice["Infinity"] 0/0/false/false  0/0/false/false 
slice["-Infinity","2"] 2/2/false/false 1,8 2/2/false/false 1,8
slice["0","-Infinity"] 0/0/false/false  0/0/false/false 
slice["2","undefined"] 4/4/false/false 15,22,29,36 4/4/false/false 15,22,29,36
slice["null","3"] 3/3/false/false 1,8,15 3/3/false/false 1,8,15
true
true
TypeError
TypeError
2
TypeError
true
3
7
6
3
3
TypeError
TypeError
TypeError
function
1099999
9
undefined`, 0, false}})
}

// TestCoreArrayBufferImmutable: sliceToImmutable and transferToImmutable, past node: the result is
// immutable and fixed-length, and its views cannot write; transferToImmutable detaches the source
// and refuses an immutable one; sliceToImmutable leaves the source be.
func TestCoreArrayBufferImmutable(t *testing.T) {
	runCoreCases(t, []coreCase{{`var out = [];
function tr(f) { try { return f(); } catch (e) { return e.constructor.name; } }
function mk(n, max) { var a = max === undefined ? new ArrayBuffer(n) : new ArrayBuffer(n, {maxByteLength: max}); var u = new Uint8Array(a); for (var i = 0; i < n; i++) u[i] = i + 1; return a; }
function info(a) { return a.byteLength + '/' + a.maxByteLength + '/' + a.resizable + '/' + a.immutable + '/' + a.detached + ' ' + (a.detached ? '' : Array.prototype.join.call(new Uint8Array(a), ',')); }
[[], [1], [1, 3], [-2], [-2, -1], [3, 1], [0, 100], [100], ['1', '3'], [NaN, 2], [1.9, 3.2], [-Infinity, Infinity]].forEach(function (a) {
  var s = mk(5), r = s.sliceToImmutable.apply(s, a), z = mk(5, 9), q = z.sliceToImmutable.apply(z, a);
  out.push(JSON.stringify(a.map(String)) + ' ' + info(r) + ' | ' + info(s) + ' | ' + info(q) + ' | ' + info(z));
});
[[], [undefined], [0], [3], [5], [8], [-1], [NaN], [2.5]].forEach(function (a) {
  var s = mk(5), r = tr(function () { return s.transferToImmutable.apply(s, a); }), z = mk(5, 9), q = tr(function () { return z.transferToImmutable.apply(z, a); });
  out.push(JSON.stringify(a.map(String)) + ' ' + (typeof r === 'string' ? r : info(r)) + ' | ' + info(s) + ' | ' + (typeof q === 'string' ? q : info(q)) + ' | ' + info(z));
});
var im = mk(4).transferToImmutable(), v = new Uint8Array(im);
out.push(tr(function () { v[0] = 9; return v[0]; }), tr(function () { im.transferToImmutable(); }), tr(function () { im.transfer(); }), tr(function () { im.resize(1); }), tr(function () { return im.slice(1).immutable; }), tr(function () { return im.sliceToImmutable(1).byteLength; }), im.byteLength);
var d = mk(4); d.transfer(); out.push(tr(function () { d.sliceToImmutable(); }), tr(function () { d.transferToImmutable(); }));
out.push(tr(function () { ArrayBuffer.prototype.sliceToImmutable.call({}); }), tr(function () { ArrayBuffer.prototype.transferToImmutable.call(new SharedArrayBuffer(2)); }));
var big = new ArrayBuffer(1100000); new Uint8Array(big)[1099999] = 4; var bi = big.sliceToImmutable(1), bt = big.transferToImmutable(); out.push(bi.byteLength, bi.immutable, new Uint8Array(bt)[1099999], big.detached, bt.immutable);
out.push(tr(function () { var s = mk(6, 9); return s.sliceToImmutable({valueOf: function () { s.resize(2); return 0; }}, 5); }));
out.join('\n')`, `[] 5/5/false/true/false 1,2,3,4,5 | 5/5/false/false/false 1,2,3,4,5 | 5/5/false/true/false 1,2,3,4,5 | 5/9/true/false/false 1,2,3,4,5
["1"] 4/4/false/true/false 2,3,4,5 | 5/5/false/false/false 1,2,3,4,5 | 4/4/false/true/false 2,3,4,5 | 5/9/true/false/false 1,2,3,4,5
["1","3"] 2/2/false/true/false 2,3 | 5/5/false/false/false 1,2,3,4,5 | 2/2/false/true/false 2,3 | 5/9/true/false/false 1,2,3,4,5
["-2"] 2/2/false/true/false 4,5 | 5/5/false/false/false 1,2,3,4,5 | 2/2/false/true/false 4,5 | 5/9/true/false/false 1,2,3,4,5
["-2","-1"] 1/1/false/true/false 4 | 5/5/false/false/false 1,2,3,4,5 | 1/1/false/true/false 4 | 5/9/true/false/false 1,2,3,4,5
["3","1"] 0/0/false/true/false  | 5/5/false/false/false 1,2,3,4,5 | 0/0/false/true/false  | 5/9/true/false/false 1,2,3,4,5
["0","100"] 5/5/false/true/false 1,2,3,4,5 | 5/5/false/false/false 1,2,3,4,5 | 5/5/false/true/false 1,2,3,4,5 | 5/9/true/false/false 1,2,3,4,5
["100"] 0/0/false/true/false  | 5/5/false/false/false 1,2,3,4,5 | 0/0/false/true/false  | 5/9/true/false/false 1,2,3,4,5
["1","3"] 2/2/false/true/false 2,3 | 5/5/false/false/false 1,2,3,4,5 | 2/2/false/true/false 2,3 | 5/9/true/false/false 1,2,3,4,5
["NaN","2"] 2/2/false/true/false 1,2 | 5/5/false/false/false 1,2,3,4,5 | 2/2/false/true/false 1,2 | 5/9/true/false/false 1,2,3,4,5
["1.9","3.2"] 2/2/false/true/false 2,3 | 5/5/false/false/false 1,2,3,4,5 | 2/2/false/true/false 2,3 | 5/9/true/false/false 1,2,3,4,5
["-Infinity","Infinity"] 5/5/false/true/false 1,2,3,4,5 | 5/5/false/false/false 1,2,3,4,5 | 5/5/false/true/false 1,2,3,4,5 | 5/9/true/false/false 1,2,3,4,5
[] 5/5/false/true/false 1,2,3,4,5 | 0/0/false/false/true  | 5/5/false/true/false 1,2,3,4,5 | 0/0/true/false/true 
["undefined"] 5/5/false/true/false 1,2,3,4,5 | 0/0/false/false/true  | 5/5/false/true/false 1,2,3,4,5 | 0/0/true/false/true 
["0"] 0/0/false/true/false  | 0/0/false/false/true  | 0/0/false/true/false  | 0/0/true/false/true 
["3"] 3/3/false/true/false 1,2,3 | 0/0/false/false/true  | 3/3/false/true/false 1,2,3 | 0/0/true/false/true 
["5"] 5/5/false/true/false 1,2,3,4,5 | 0/0/false/false/true  | 5/5/false/true/false 1,2,3,4,5 | 0/0/true/false/true 
["8"] 8/8/false/true/false 1,2,3,4,5,0,0,0 | 0/0/false/false/true  | 8/8/false/true/false 1,2,3,4,5,0,0,0 | 0/0/true/false/true 
["-1"] RangeError | 5/5/false/false/false 1,2,3,4,5 | RangeError | 5/9/true/false/false 1,2,3,4,5
["NaN"] 0/0/false/true/false  | 0/0/false/false/true  | 0/0/false/true/false  | 0/0/true/false/true 
["2.5"] 2/2/false/true/false 1,2 | 0/0/false/false/true  | 2/2/false/true/false 1,2 | 0/0/true/false/true 
1
TypeError
TypeError
TypeError
false
3
4
TypeError
TypeError
TypeError
TypeError
1099999
true
4
true
true
RangeError`, 0, false}})
}

// TestCoreArrayBufferInMachineCode: resize, transfer, transferToFixedLength, slice, sliceToImmutable and
// transferToImmutable of small buffers run in machine code, none left to Go, called from the bytecode
// tier and from baseline code (WithNative).
func TestCoreArrayBufferInMachineCode(t *testing.T) {
	src := `var s = 0;
for (var r = 0; r < 20; r++) {
  var a = new ArrayBuffer(8, {maxByteLength: 16}); new Uint8Array(a)[1] = 3;
  a.resize(12); s += a.byteLength; a.resize(4); s += a.byteLength;
  var b = a.transfer(); s += b.byteLength + new Uint8Array(b)[1] + a.byteLength;
  var c = b.transferToFixedLength(6); s += c.byteLength + (c.resizable ? 100 : 0);
  var d = c.sliceToImmutable(1, 3); s += d.byteLength + (d.immutable ? 10 : 0) + c.slice(1, 4).byteLength;
  var e = c.transferToImmutable(); s += e.byteLength + (e.immutable ? 1000 : 0);
}
s`
	for _, native := range []bool{false, true} {
		opts := []Option{WithHandoffCensus()}
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.LoadProgram(compileProgram(t, src)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != "21000" {
			t.Errorf("native %v: got %s", native, s)
		}
		for _, w := range []int{coreout.WholeArrayBufferResize, coreout.WholeArrayBufferTransfer, coreout.WholeArrayBufferTransferToFixedLength,
			coreout.WholeArrayBufferTransferToImmutable, coreout.WholeArrayBufferSliceToImmutable} {
			if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", w)]; n != 0 {
				t.Errorf("native %v, whole %d: %d calls left to Go", native, w, n)
			}
		}
		if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeArrayBufferSlice)]; n != 1 {
			t.Errorf("native %v: %d slices left to Go, want the first, which arms the species protector", native, n)
		}
	}
}

// TestCoreArrayBufferSliceSpecies: slice finds its species constructor as node does after each way a
// program can change it, however many slices ran before in machine code: a constructor of the buffer's
// own, of the prototype (assigned, defined, deleted), a species of the constructor, another prototype
// and a subclass.
func TestCoreArrayBufferSliceSpecies(t *testing.T) {
	runCoreCases(t, []coreCase{
		{`var log = []; function warm() { for (var i = 0; i < 3; i++) new ArrayBuffer(8).slice(1); }
warm(); var a = new ArrayBuffer(8); a.constructor = {[Symbol.species]: function (n) { log.push('s' + n); return new ArrayBuffer(n + 2); }};
log.push(a.slice(2).byteLength, new ArrayBuffer(8).slice(3).byteLength); log.join()`, `s6,8,5`, coreout.WholeArrayBufferSlice, true},
		{`var log = []; function warm() { for (var i = 0; i < 3; i++) new ArrayBuffer(8).slice(1); }
warm(); var Other = {[Symbol.species]: function (n) { log.push('o' + n); return new ArrayBuffer(n + 1); }}; ArrayBuffer.prototype.constructor = Other;
log.push(new ArrayBuffer(8).slice(2).byteLength); log.join()`, `o6,7`, coreout.WholeArrayBufferSlice, true},
		{`var log = []; function warm() { for (var i = 0; i < 3; i++) new ArrayBuffer(8).slice(1); }
warm(); function Custom(n) { log.push('c' + n); return new ArrayBuffer(n + 5); }
Object.defineProperty(ArrayBuffer, Symbol.species, {get: function () { return Custom; }, configurable: true});
log.push(new ArrayBuffer(8).slice(2).byteLength); log.join()`, `c6,11`, coreout.WholeArrayBufferSlice, true},
		{`var log = []; function warm() { for (var i = 0; i < 3; i++) new ArrayBuffer(8).slice(1); }
warm(); var a = new ArrayBuffer(8); var p = Object.create(ArrayBuffer.prototype); p.constructor = {[Symbol.species]: function (n) { log.push('p' + n); return new ArrayBuffer(n + 3); }};
Object.setPrototypeOf(a, p); log.push(a.slice(2).byteLength, new ArrayBuffer(8).slice(2).byteLength); log.join()`, `p6,9,6`, coreout.WholeArrayBufferSlice, true},
		{`var log = []; function warm() { for (var i = 0; i < 3; i++) new ArrayBuffer(8).slice(1); }
warm(); class My extends ArrayBuffer { constructor(n) { super(n); log.push('m' + n); } }
log.push(new My(8).slice(2) instanceof My, new My(8).slice(2).byteLength); log.join()`, `m8,m6,m8,m6,true,6`, coreout.WholeArrayBufferSlice, true},
		{`var log = []; function warm() { for (var i = 0; i < 3; i++) new ArrayBuffer(8).slice(1); }
warm(); delete ArrayBuffer.prototype.constructor; Object.prototype.constructor = {[Symbol.species]: function (n) { log.push('x' + n); return new ArrayBuffer(n); }};
log.push(new ArrayBuffer(8).slice(2).byteLength); log.join()`, `x6,6`, coreout.WholeArrayBufferSlice, true},
		{`var log = []; function warm() { for (var i = 0; i < 3; i++) new ArrayBuffer(8).slice(1); }
warm(); Object.defineProperty(ArrayBuffer, Symbol.species, {value: undefined, configurable: true});
log.push(new ArrayBuffer(8).slice(2).byteLength); Object.defineProperty(ArrayBuffer, Symbol.species, {value: null, configurable: true}); log.push(new ArrayBuffer(8).slice(1).byteLength); log.join()`, `6,7`, coreout.WholeArrayBufferSlice, true},
		{`var log = []; function warm() { for (var i = 0; i < 3; i++) new ArrayBuffer(8).slice(1); }
warm(); var s = 0; for (var i = 0; i < 20; i++) s += new ArrayBuffer(8).slice(i & 3).byteLength; log.push(s); log.join()`, `130`, coreout.WholeArrayBufferSlice, true},
		{`var log = []; function warm() { for (var i = 0; i < 3; i++) new ArrayBuffer(8).slice(1); }
warm(); ArrayBuffer.prototype.constructor = ArrayBuffer; log.push(new ArrayBuffer(8).slice(2).byteLength);
Object.defineProperty(ArrayBuffer.prototype, 'constructor', {value: function (n) { log.push('d' + n); return new ArrayBuffer(n); }}); log.push(new ArrayBuffer(8).slice(2).byteLength); log.join()`, `6,6`, coreout.WholeArrayBufferSlice, true},
		{`var log = []; function Custom(n) { log.push('c' + n); return new ArrayBuffer(n + 5); }
Object.defineProperty(ArrayBuffer, Symbol.species, {get: function () { return Custom; }, configurable: true});
for (var i = 0; i < 3; i++) log.push(new ArrayBuffer(8).slice(2).byteLength); log.join()`, `c6,11,c6,11,c6,11`, coreout.WholeArrayBufferSlice, true},
		{`var log = []; var Other = {[Symbol.species]: function (n) { log.push('o' + n); return new ArrayBuffer(n + 1); }}; ArrayBuffer.prototype.constructor = Other;
for (var i = 0; i < 3; i++) log.push(new ArrayBuffer(8).slice(2).byteLength); log.join()`, `o6,7,o6,7,o6,7`, coreout.WholeArrayBufferSlice, true},
		{`var log = []; function warm() { for (var i = 0; i < 3; i++) new ArrayBuffer(8).slice(1); }
warm(); var d = Object.getOwnPropertyDescriptor(ArrayBuffer, Symbol.species); var other = {[Symbol.species]: function (n) { log.push('r' + n); return new ArrayBuffer(n + 4); }};
ArrayBuffer.prototype.constructor = other; log.push(new ArrayBuffer(8).slice(2).byteLength); ArrayBuffer.prototype.constructor = ArrayBuffer; log.push(new ArrayBuffer(8).slice(2).byteLength, new ArrayBuffer(8).slice(1).byteLength); log.join()`, `r6,10,6,7`, coreout.WholeArrayBufferSlice, true},
		{`var log = []; function warm() { for (var i = 0; i < 3; i++) new ArrayBuffer(8).slice(1); }
warm(); var a = new ArrayBuffer(8); delete ArrayBuffer[Symbol.species]; log.push(new ArrayBuffer(8).slice(2).byteLength); log.join()`, `6`, coreout.WholeArrayBufferSlice, true},
	})
}

// TestCoreArrayBufferExternal: a buffer whose bytes are the embedder's cannot be transferred, and
// slice and sliceToImmutable copy its bytes, as in Go, while the kernels leave it to Go.
func TestCoreArrayBufferExternal(t *testing.T) {
	data := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	v := New(mem.New(1<<24, 1<<18), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, `var out = [];
function tr(f) { try { return f(); } catch (e) { return e.constructor.name; } }
for (var i = 0; i < 3; i++) {
  out.push(tr(function () { return ab.transfer(); }), tr(function () { return ab.transferToFixedLength(2); }), tr(function () { return ab.transferToImmutable(); }), tr(function () { return ab.resize(2); }));
  out.push(Array.prototype.join.call(new Uint8Array(ab.slice(2, 5)), ','), Array.prototype.join.call(new Uint8Array(ab.sliceToImmutable(6)), ','), ab.byteLength, ab.detached);
}
out.join('|')`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	ab, err := v.NewExternalArrayBuffer(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("ab", ab); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	one := "TypeError|TypeError|TypeError|TypeError|3,4,5|7,8|8|false"
	if want := one + "|" + one + "|" + one; v.ToString(got) != want {
		t.Errorf("got %q, want %q", v.ToString(got), want)
	}
	for _, w := range []int{coreout.WholeArrayBufferResize, coreout.WholeArrayBufferTransfer, coreout.WholeArrayBufferTransferToFixedLength,
		coreout.WholeArrayBufferTransferToImmutable, coreout.WholeArrayBufferSlice, coreout.WholeArrayBufferSliceToImmutable} {
		if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", w)]; n != 3 {
			t.Errorf("whole %d: %d calls left to Go, want all 3", w, n)
		}
	}
}

// TestCoreArrayBufferDirtyHeap: the bytes a new buffer holds past the ones copied are zero, and a
// resizable buffer made by transfer reserves its maximum, though the memory it is made in holds what
// a collected buffer left there.
func TestCoreArrayBufferDirtyHeap(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.EvalScript(`for (var i = 0; i < 2000; i++) { new Uint8Array(new ArrayBuffer(300)).fill(255); } 0`); err != nil {
		t.Fatal(err)
	}
	v.collect()
	if _, err := v.EvalScript(`var out = [];
function by(a) { return Array.prototype.join.call(new Uint8Array(a), ','); }
var t = new ArrayBuffer(4); new Uint8Array(t).set([1, 2, 3, 4]);
var u = t.transfer(40); out.push(by(u));
var w = u.slice(2, 30); out.push(by(w));
var r = new ArrayBuffer(8, {maxByteLength: 64}); new Uint8Array(r).fill(9);
var r2 = r.transfer(10); out.push(by(r2)); r2.resize(60); out.push(by(r2));
var r3 = r2.transferToFixedLength(50); out.push(by(r3));
var q = new ArrayBuffer(4, {maxByteLength: 16}); new Uint8Array(q).fill(5);
var base = new ArrayBuffer(16); new Uint8Array(base).fill(7);
var qt = q.transfer(2); var nb = base.slice(0); var nb2 = base.slice(0, 8);
qt.resize(16); out.push(by(qt), by(nb), nb.byteLength, by(nb2), nb2.byteLength, by(nb.slice(0)));
var z = new ArrayBuffer(0); out.push(by(z.transfer(37)));
var s1 = new ArrayBuffer(9); new Uint8Array(s1).fill(3); out.push(by(s1.slice(5, 8)), by(s1.slice(9)));
out.push('end'); 0`); err != nil {
		t.Fatal(err)
	}
	v.collect()
	got, err := v.EvalScript(`out.join('\n')`)
	if err != nil {
		t.Fatal(err)
	}
	if want := `1,2,3,4,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0
3,4,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0
9,9,9,9,9,9,9,9,0,0
9,9,9,9,9,9,9,9,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0
9,9,9,9,9,9,9,9,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0
5,5,0,0,0,0,0,0,0,0,0,0,0,0,0,0
7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7
16
7,7,7,7,7,7,7,7
8
7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7
0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0
3,3,3

end`; v.ToString(got) != want {
		t.Errorf("got %q, want %q", v.ToString(got), want)
	}
}

// TestCoreArrayBufferPollsFirst: with an interrupt requested, the kernels that make a buffer decline
// before they make it or detach the source, as only the Go entry's run is made again.
func TestCoreArrayBufferPollsFirst(t *testing.T) {
	vm := kbuildVM(t)
	if _, err := vm.EvalScript(`var ab = new ArrayBuffer(8, {maxByteLength: 16}); new Uint8Array(ab).fill(7); ab.slice(); 0`); err != nil {
		t.Fatal(err)
	}
	ab, err := vm.EvalScript("ab")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		k    jitcore.HandKernel
	}{
		{"transfer", jitcore.GenArrayBufferTransfer},
		{"transferToFixedLength", jitcore.GenArrayBufferTransferToFixedLength},
		{"transferToImmutable", jitcore.GenArrayBufferTransferToImmutable},
		{"slice", jitcore.GenArrayBufferSlice},
		{"sliceToImmutable", jitcore.GenArrayBufferSliceToImmutable},
	} {
		vm.mem.WriteUint32(mem.HdrInterrupt, 1)
		region := []value.Value{ab, value.Undefined}
		declined := jitcore.Call(c.k, vm.mem.Bytes(), region, 0)
		vm.mem.WriteUint64(mem.HdrCoreOut, 0)
		vm.mem.WriteUint32(mem.HdrInterrupt, 0)
		vm.mem.CloseRoom()
		if !declined {
			t.Errorf("%s: ran to its end with an interrupt requested", c.name)
		}
		if ok, err := vm.EvalScript(`ab.detached === false && ab.byteLength === 8`); err != nil || ok != value.True {
			t.Errorf("%s: detached the source before it declined (%v, %v)", c.name, ok, err)
		}
	}
}

// TestCoreArrayBufferSliceRealms: each realm has its own ArrayBuffer species protector: a species
// constructor set in one realm before its first slice, or after, is the one its own slices use and no
// other realm's.
func TestCoreArrayBufferSliceRealms(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	const species = `var log = [];
function set(extra) { ArrayBuffer.prototype.constructor = {[Symbol.species]: function (n) { log.push('s' + n); return new ArrayBuffer(n + extra); }}; }
function run() { for (var i = 0; i < 3; i++) log.push(new ArrayBuffer(8).slice(2).byteLength); var s = log.join(); log = []; return s; }`
	eval := func(realm uint32, src string) string {
		t.Helper()
		var r value.Value
		var err error
		if realm == 0 {
			r, err = v.EvalScript(src)
		} else {
			r, err = v.EvalInRealm(realm, src)
		}
		if err != nil {
			t.Fatal(err)
		}
		return v.ToString(r)
	}
	eval(0, species)
	other, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	v.SetHostRoot(0, other)
	eval(other.Ref(), species)
	third, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	v.SetHostRoot(1, third)
	eval(third.Ref(), species)
	for _, c := range []struct {
		realm uint32
		src   string
		want  string
	}{
		{other.Ref(), "set(1); run()", "s6,7,s6,7,s6,7"},
		{0, "run()", "6,6,6"},
		{third.Ref(), "run()", "6,6,6"},
		{third.Ref(), "set(2); run()", "s6,8,s6,8,s6,8"},
		{0, "set(3); run()", "s6,9,s6,9,s6,9"},
		{other.Ref(), "run()", "s6,7,s6,7,s6,7"},
	} {
		v.forceCollect(gcForcedMajor)
		if got := eval(c.realm, c.src); got != c.want {
			t.Errorf("realm %d, %s: got %q, want %q", c.realm, c.src, got, c.want)
		}
	}
}
